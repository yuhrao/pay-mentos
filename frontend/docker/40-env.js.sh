#!/bin/sh
# Runtime configuration: the image is built once, any environment sets the gateway URL.
set -e
envsubst < /env.js.template > /tmp/env.js
echo "env.js written (VITE_GATEWAY_URL=${VITE_GATEWAY_URL:-<unset: demo mode>})"
