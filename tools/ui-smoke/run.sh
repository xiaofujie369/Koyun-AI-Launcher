#!/bin/bash
# UI smoke test: load ui/index.html the way WebView2 NavigateToString does
# (opaque data: origin), with fake Go bindings, click through every page.
# Usage: CHROME=/path/to/chrome tools/ui-smoke/run.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
chrome=${CHROME:-$(command -v google-chrome || command -v chromium || command -v chromium-browser)}
html=$(python3 - "$here" <<'PY'
import sys
d=sys.argv[1]
page=open(d+'/../../ui/index.html',encoding='utf-8').read()
fake=open(d+'/fake.js',encoding='utf-8').read()
steps=open(d+'/steps.js',encoding='utf-8').read()
page=page.replace('<head>','<head><script>'+fake+'</script>',1).replace('</body>','<script>'+steps+'</script></body>',1)
sys.stdout.write(page)
PY
)
url="data:text/html;base64,$(printf '%s' "$html" | base64 -w0)"
title=$(timeout 60 "$chrome" --headless=new --no-sandbox --disable-gpu --virtual-time-budget=20000 --dump-dom "$url" 2>/dev/null | grep -o '<title>[^<]*</title>' | head -1)
echo "$title"
[[ "$title" == "<title>SMOKE-OK</title>" ]]
