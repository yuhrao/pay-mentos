# syntax=docker/dockerfile:1
# The Pay-mentos console: built with pnpm, served by nginx as a non-root user.
# docker build -t payments/frontend:<tag> frontend/

ARG NODE_VERSION=26

FROM node:${NODE_VERSION}-slim AS build

WORKDIR /app

# pnpm's version comes from package.json so the image can't drift from mise.
COPY package.json pnpm-lock.yaml ./
RUN npm install -g "pnpm@$(node -p "require('./package.json').packageManager.split('@')[1]")" \
    && pnpm install --frozen-lockfile

COPY . .

# The design preview (/preview) is a local-only file, gitignored on purpose:
# a clean checkout has none, and the production image doesn't need it.
RUN test -f src/pages/Preview.tsx \
        || printf 'export const Preview = () => null\n' > src/pages/Preview.tsx
RUN pnpm run build

FROM nginxinc/nginx-unprivileged:1.29-alpine

COPY docker/nginx.conf /etc/nginx/conf.d/default.conf
COPY --chmod=755 docker/40-env.js.sh /docker-entrypoint.d/40-env.js.sh
COPY docker/env.js.template /env.js.template
COPY --from=build --chown=101:101 /app/dist /app

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
