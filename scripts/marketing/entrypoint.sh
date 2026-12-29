#!/bin/sh
# Builds the VS Code extension of this checkout, records the review and renders it.
set -eu
mkdir -p /work/bin /work/vscode-extension /output /media
cp /src/cli/build/linux/git-review /work/bin/git-review
chmod +x /work/bin/git-review
cp /src/vscode-extension/package.json /src/vscode-extension/package-lock.json \
    /src/vscode-extension/esbuild.js /src/vscode-extension/tsconfig.json /work/vscode-extension/
cp -R /src/vscode-extension/src /src/vscode-extension/scripts /src/vscode-extension/media /work/vscode-extension/
chown -R node:node /work /output /media
exec su node -c '
set -e
export PATH=/work/bin:$PATH DISPLAY=:99 VSCODE_CLI=1
cd /work/vscode-extension
npm ci && npm run compile
node -e "require(\"@vscode/test-electron\").downloadAndUnzipVSCode(\"1.136.1\")"
Xvfb :99 -screen 0 1600x900x24 -ac >/tmp/xvfb.log 2>&1 &
sleep 1
node /src/scripts/marketing/launch.cjs
ready="fetch(\"http://127.0.0.1:9333/json\").then(r=>r.json()).then(t=>process.exit(t.some(x=>x.title===\"login-service\")?0:1),()=>process.exit(1))"
for i in $(seq 1 60); do node -e "$ready" && break; sleep .5; done
sleep 4
node /src/scripts/marketing/capture.cjs
node /src/scripts/marketing/render.mjs /output /media vscode'
