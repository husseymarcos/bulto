#!/usr/bin/env bash
set -e; URL=$1; mkdir -p .lh
if [ -z "${CHROME_PATH:-}" ]; then
  if [ -x /tmp/chromium ]; then
    CHROME_PATH=/tmp/chromium
  else
    CHROME_PATH=$(ls -d "$HOME"/.cache/ms-playwright/chromium-*/chrome-linux*/chrome 2>/dev/null | head -n1 || true)
  fi
  [ -n "$CHROME_PATH" ] && export CHROME_PATH
fi
for f in mobile desktop; do
  for i in 1 2 3; do
    npx -y lighthouse@latest "$URL" --only-categories=performance --quiet --no-enable-error-reporting \
      --chrome-flags="--headless=new --no-sandbox --disable-gpu" --output=json --output-path=.lh/$f-$i.json \
      $([ $f = desktop ] && echo --preset=desktop)
  done
  echo "$f median: $(for i in 1 2 3; do jq '.categories.performance.score*100|round' .lh/$f-$i.json; done | sort -n | sed -n 2p)"
done
echo "--- mobile fixes, biggest first ---"
jq -r '[.audits[] | select(.score!=null and .score<1 and .metricSavings!=null)]
  | sort_by(-((.metricSavings.LCP//0)+(.metricSavings.FCP//0)+(.metricSavings.TBT//0)))
  | .[] | "\(.id) \(.metricSavings) \(.title)"' .lh/mobile-3.json
