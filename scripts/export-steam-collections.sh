#!/usr/bin/env bash
# Export Steam library collections to steam_collections.json for upload to
# Nisaba's Sync page. Pass --steam-dir or set STEAM_DIR if auto-detection fails.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec python3 "$script_dir/export_steam_collections.py" "$@"
