#!/usr/bin/env bash
# Keeps the bus poller alive. Run by cron every 10 minutes and at boot.
set -u
PROJ="$HOME/projects/blr-drive-time-map"
LOG="$PROJ/data/guard.log"
if pgrep -f "scripts/poll""er.py" > /dev/null; then
  exit 0
fi
date -Is >> "$LOG"
echo "poller not running, starting it" >> "$LOG"
cd "$PROJ" || exit 1
setsid nohup python3 scripts/poller.py >> "$PROJ/data/poller.out" 2>&1 < /dev/null &
