#!/usr/bin/env bash
# Run the Heroic library exporter with the platform's Heroic config directory.
# Override with HEROIC_DIR=/path/to/heroic if needed.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if [[ -z "${HEROIC_DIR:-}" ]]; then
    if [[ -d "$HOME/.config/heroic/store_cache" ]]; then
        HEROIC_DIR="$HOME/.config/heroic"
    elif [[ -d "$HOME/Library/Application Support/heroic/store_cache" ]]; then
        HEROIC_DIR="$HOME/Library/Application Support/heroic"
    else
        HEROIC_DIR="$HOME/.config/heroic"
    fi
fi

exec python3 "$script_dir/export_heroic_library.py" --heroic-dir "$HEROIC_DIR" "$@"
