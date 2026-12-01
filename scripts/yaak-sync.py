#!/usr/bin/env python3
"""Reconcile docs/yaak-paymentos.json into the live Yaak workspace.

`yaak import` cannot sync an export back into its own workspace (it duplicates
everything, yaak 2026.9.1), so this script reconciles via the `yaak` CLI
instead: matching by folder path + request name, updating in place, creating
missing items and deleting extras. Response-chaining `request='<id>'`
references in the file are remapped to the live workspace's IDs.
"""

import argparse
import json
import re
import subprocess
import sys
from tempfile import NamedTemporaryFile

CHAIN_REF = re.compile(r"request='([^']+)'")


def run(*args, stdin=None):
    r = subprocess.run(args, capture_output=True, text=True, input=stdin)
    if r.returncode != 0:
        sys.exit(f"yaak command failed: {args}\n{r.stdout}{r.stderr}")
    return r.stdout.strip()


def read_file(path):
    with open(path) as f:
        return json.load(f)


def export_live(workspace_id):
    with NamedTemporaryFile(suffix=".json") as tmp:
        run("yaak", "export", tmp.name, workspace_id, "--include-private-environments")
        with open(tmp.name) as f:
            return json.load(f)


# request identity inside the file: (folder path, name, method)
def folder_path(folders_by_id, folder_id):
    parts = []
    while folder_id:
        f = folders_by_id.get(folder_id)
        if not f:
            break
        parts.append(f["name"])
        folder_id = f.get("folderId")
    return "/".join(reversed(parts))


def request_key(r, folders_by_id):
    return (folder_path(folders_by_id, r.get("folderId")), r["name"], r["method"])


def ref_map(resources):
    """file request id -> (path, name, method)."""
    fb = {f["id"]: f for f in resources["folders"]}
    return {r["id"]: request_key(r, fb) for r in resources["httpRequests"]}


def rewrite_refs(text, id_to_key, key_to_live_id, new_ids=None):
    def sub(m):
        k = id_to_key.get(m.group(1))
        if k and k in key_to_live_id:
            return f"request='{key_to_live_id[k]}'"
        return m.group(0)
    return CHAIN_REF.sub(sub, text)


def norm_headers(headers):
    return sorted((h.get("enabled"), h.get("name"), h.get("value")) for h in (headers or []))


def sig_request(r):
    return json.dumps({
        "url": r.get("url"), "method": r.get("method"),
        "body": r.get("body"), "bodyType": r.get("bodyType"),
        "headers": norm_headers(r.get("headers")),
        "description": r.get("description"),
        "authentication": r.get("authentication"),
        "authenticationType": r.get("authenticationType"),
        "urlParameters": sorted(r.get("urlParameters") or [], key=lambda p: p.get("name", "")),
    }, sort_keys=True)


def sync(file_doc, workspace_id, apply=True):
    stats = {"created": 0, "updated": 0, "deleted": 0, "unchanged": 0}

    file_folders = {f["id"]: f for f in file_doc["resources"]["folders"]}
    file_reqs = file_doc["resources"]["httpRequests"]
    fkey = {r["id"]: request_key(r, file_folders) for r in file_reqs}
    fkey_to_id = {k: r["id"] for r in file_reqs for k in [fkey[r["id"]]]}

    live_doc = export_live(workspace_id)
    live_folders = {f["id"]: f for f in live_doc["resources"]["folders"]}
    live_reqs = live_doc["resources"]["httpRequests"]
    lkey = {r["id"]: request_key(r, live_folders) for r in live_reqs}
    lkey_to_id = {k: r["id"] for r in live_reqs for k in [lkey[r["id"]]]}

    def key_to_live(key, extra=None):
        m = dict(lkey_to_id)
        if extra:
            m.update(extra)
        return m.get(key)

    # 1. delete live requests absent from file
    for r in live_reqs:
        if lkey[r["id"]] not in fkey_to_id:
            if apply:
                run("yaak", "request", "delete", r["id"], "--yes")
            stats["deleted"] += 1
            print(f"- request {lkey[r['id']][1]!r} ({lkey[r['id']][2]}) [{lkey[r['id']][0]}]")

    # 2. delete live folders absent from file (children gone via request deletes)
    file_paths = {folder_path(file_folders, f["id"]) for f in file_folders.values()}
    live_order = sorted(live_folders.values(), key=lambda f: len(folder_path(live_folders, f["id"])), reverse=True)
    for f in live_order:
        p = folder_path(live_folders, f["id"])
        if p not in file_paths:
            if apply:
                run("yaak", "folder", "delete", f["id"], "--yes")
            stats["deleted"] += 1
            print(f"- folder {p}")

    # 3. update live folders' parent/description if changed
    live_ids_by_path = {folder_path(live_folders, f["id"]): f["id"] for f in live_folders.values()}

    def payload_folder(f):
        return {"id": f["id"], "name": f["name"], "folderId": parent_id(f) or None,
                "description": f.get("description")}

    new_live_folder_by_path = {}

    # 4. create missing folders (parents first)
    def parent_id(f):
        pid = f.get("folderId")
        return created_folder_ids.get(pid) or (live_ids_by_path.get(folder_path(file_folders, pid)) if pid else None)

    created_folder_ids = {}
    ordered = sorted(file_folders.values(), key=lambda f: len(folder_path(file_folders, f["id"])))
    for f in ordered:
        path = folder_path(file_folders, f["id"])
        if path in live_ids_by_path:
            new_live_folder_by_path[path] = live_ids_by_path[path]
            continue
        parent = created_folder_ids.get(f.get("folderId")) or live_ids_by_path.get(
            folder_path(file_folders, f.get("folderId"))) if f.get("folderId") else None
        payload = {"workspaceId": workspace_id, "name": f["name"],
                   "folderId": parent, "description": f.get("description")}
        out = run("yaak", "folder", "create", "--json", json.dumps(payload))
        fid = out.rsplit(":", 1)[-1].strip()
        created_folder_ids[f["id"]] = fid
        new_live_folder_by_path[path] = fid
        stats["created"] += 1
        print(f"+ folder {path}")

    live_folder_ids = dict(live_ids_by_path)
    live_folder_ids.update(new_live_folder_by_path)

    # 5. create missing / update changed requests
    created_request_ids = {}  # file request id -> live id (for ref remaps of new targets)
    for r in file_reqs:
        key = fkey[r["id"]]
        path = key[0]
        live_id = lkey_to_id.get(key)
        r2 = dict(r)
        r2.pop("id", None); r2.pop("createdAt", None); r2.pop("updatedAt", None)
        r2.pop("workspaceId", None)
        r2["folderId"] = live_folder_ids.get(path)
        if live_id is None:
            payload = json.dumps(r2)
            payload = CHAIN_REF.sub(
                lambda m: "request='" + (key_to_live(fkey[m.group(1)]) or m.group(1)) + "'", payload)
            out = run("yaak", "request", "create", workspace_id, "--json", payload)
            nid = out.rsplit(":", 1)[-1].strip()
            created_request_ids[r["id"]] = nid
            stats["created"] += 1
            print(f"+ request {r['name']!r} ({r['method']}) [{path}] -> {nid}")
        else:
            if sig_request(json.loads(rewrite_refs(json.dumps(r), fkey, lkey_to_id,
                                                   created_request_ids))) != sig_request(
                    [x for x in live_reqs if x["id"] == live_id][0]):
                payload = json.dumps({"id": live_id, **r2})
                payload = CHAIN_REF.sub(
                    lambda m: "request='" + (key_to_live(fkey[m.group(1)]) or m.group(1)) + "'", payload)
                run("yaak", "request", "update", "--json", payload)
                stats["updated"] += 1
                print(f"~ request {r['name']!r} ({r['method']}) [{path}]")
            else:
                stats["unchanged"] += 1

    # 6. patch refs of newly created requests whose targets were also new
    if created_request_ids:
        new_keys = {r["id"]: fkey[r["id"]] for r in file_reqs if r["id"] in created_request_ids}
        new_key_to_id = {new_keys[rid]: nid for rid, nid in created_request_ids.items()}
        all_key_to_id = dict(lkey_to_id); all_key_to_id.update(new_key_to_id)
        for rid, nid in created_request_ids.items():
            r = [x for x in file_reqs if x["id"] == rid][0]
            blob = json.dumps(r)
            if not CHAIN_REF.search(blob):
                continue
            patched = json.loads(
                CHAIN_REF.sub(lambda m: "request='" + (all_key_to_id.get(fkey[m.group(1)]) or m.group(1)) + "'",
                              json.dumps({"id": nid, "url": r["url"], "body": r["body"],
                                          "headers": r["headers"], "urlParameters": r.get("urlParameters", [])})))
            run("yaak", "request", "update", "--json", json.dumps(patched))

    # 7. sync environments (by name: variables only)
    file_envs = {e["name"]: e for e in file_doc["resources"]["environments"]}
    live_envs = {e["name"]: e for e in live_doc["resources"]["environments"]}
    for name, fe in file_envs.items():
        le = live_envs.get(name)
        want = {v["name"]: (v.get("enabled"), v.get("value")) for v in fe.get("variables", [])}
        have = {v["name"]: (v.get("enabled"), v.get("value")) for v in (le or {}).get("variables", [])}
        if want == have:
            continue
        if le is None:
            payload = {"workspaceId": workspace_id, "name": name, "public": fe.get("public", True),
                       "variables": fe.get("variables", [])}
            run("yaak", "environment", "create", "--json", json.dumps(payload))
            stats["created"] += 1
            print(f"+ environment {name!r}")
        else:
            run("yaak", "environment", "update", "--json", json.dumps(
                {"id": le["id"], "variables": fe.get("variables", [])}))
            stats["updated"] += 1
            print(f"~ environment {name!r}")

    verb = "Synced" if apply else "Would sync"
    print(f"{verb}: +{stats['created']} ~{stats['updated']} -{stats['deleted']} ={stats['unchanged']}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("file", help="yaak export JSON (source of truth)")
    ap.add_argument("--workspace-id", required=True)
    ap.add_argument("--dry-run", action="store_true", help="print plan without changing anything")
    args = ap.parse_args()
    sync(read_file(args.file), args.workspace_id, apply=not args.dry_run)


if __name__ == "__main__":
    main()
