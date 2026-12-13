#!/bin/sh
# Installs LimaClip as a background service for the current user.
#   macOS: a launchd agent (~/Library/LaunchAgents/com.limaclip.plist)
#   Linux: a systemd user unit (~/.config/systemd/user/limaclip.service)
# Usage: service/install.sh [path-to-limaclip-binary]   (default: bin/limaclip)
set -eu

here=$(cd "$(dirname "$0")" && pwd)
bin=${1:-"$here/../bin/limaclip"}
if [ ! -x "$bin" ]; then
    echo "binary not found: $bin (run 'wails3 build' first)" >&2
    exit 1
fi
bin=$(cd "$(dirname "$bin")" && pwd)/$(basename "$bin")

case "$(uname -s)" in
Darwin)
    log="$HOME/Library/Logs/limaclip.log"
    plist="$HOME/Library/LaunchAgents/com.limaclip.plist"
    domain="gui/$(id -u)"
    mkdir -p "$(dirname "$plist")" "$(dirname "$log")"
    launchctl bootout "$domain/com.limaclip" 2>/dev/null || true
    sed -e "s|@BIN@|$bin|" -e "s|@LOG@|$log|" "$here/com.limaclip.plist" >"$plist"
    launchctl bootstrap "$domain" "$plist"
    cat <<MSG
Installed. Commands:
  start:  launchctl kickstart $domain/com.limaclip
  stop:   launchctl kill TERM $domain/com.limaclip
  logs:   tail -f $log
MSG
    ;;
Linux)
    unit="$HOME/.config/systemd/user/limaclip.service"
    mkdir -p "$(dirname "$unit")"
    sed -e "s|@BIN@|$bin|" "$here/limaclip.service" >"$unit"
    systemctl --user daemon-reload
    cat <<MSG
Installed. Commands:
  start:  systemctl --user start limaclip
  stop:   systemctl --user stop limaclip
  logs:   journalctl --user -u limaclip -f
MSG
    ;;
*)
    echo "unsupported OS: $(uname -s)" >&2
    exit 1
    ;;
esac
