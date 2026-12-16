#!/usr/bin/env python3
"""Export Heroic's existing local library cache without running Heroic."""
import argparse
import csv
import json
from pathlib import Path
import sys

# Each store maps to one or more (cache filename, library key) candidates.
# Heroic writes the unified library caches as <runner>_library.json.
STORES = (
    ("Epic Games", (("legendary_library.json", "library"),)),
    ("GOG", (("gog_library.json", "games"),)),
    ("Amazon Games", (("nile_library.json", "library"),)),
    ("Steam", (("steam_library.json", "games"),)),
    ("itch.io", (("itchio_library.json", "library"),)),
    ("Humble Bundle", (("humble_bundle_library.json", "games"),)),
)
FIELDS = (
    "store", "title", "store_id", "namespace", "developer", "is_dlc",
    "is_installed", "is_mac_native", "is_linux_native", "store_url",
    "cache_timestamp",
)

def boolean_or_none(value):
    return value if isinstance(value, bool) else None

def build_row(store, entry, stamp):
    install = entry.get("install") or {}
    extra = entry.get("extra") or {}
    return {
        "store": store,
        "title": entry.get("title"),
        "store_id": entry.get("app_name"),
        "namespace": entry.get("namespace"),
        "developer": entry.get("developer"),
        "is_dlc": boolean_or_none(install.get("is_dlc")),
        "is_installed": boolean_or_none(entry.get("is_installed")),
        "is_mac_native": boolean_or_none(entry.get("is_mac_native")),
        "is_linux_native": boolean_or_none(entry.get("is_linux_native")),
        "store_url": entry.get("store_url") or extra.get("storeUrl"),
        "cache_timestamp": stamp,
    }

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--heroic-dir", type=Path,
                        default=Path.home() / "Library/Application Support/heroic")
    parser.add_argument("--output-dir", type=Path, default=Path(__file__).resolve().parent)
    parser.add_argument("--exclude-dlc", action="store_true",
                        help="Exclude entries explicitly marked as DLC")
    args = parser.parse_args()
    rows = []
    found = 0
    for store, candidates in STORES:
        loaded = False
        saw_file = False
        missing = None
        for filename, key in candidates:
            path = args.heroic_dir / "store_cache" / filename
            if not path.exists():
                if missing is None:
                    missing = path
                continue
            saw_file = True
            try:
                data = json.loads(path.read_text(encoding="utf-8"))
                if not isinstance(data, dict):
                    raise ValueError("cache must be a JSON object")
                if key not in data:
                    # Heroic writes {} (or an object with no library key) when
                    # the store is not connected.
                    continue
                entries = data[key]
                if not isinstance(entries, list) or not all(isinstance(e, dict) for e in entries):
                    raise ValueError(f"{key} must be a list of objects")
                stamp = (data.get("__timestamp") or {}).get(key)
                store_rows = []
                skipped = 0
                for entry in entries:
                    if store == "Steam" and entry.get("isFamilyShare") is True:
                        skipped += 1
                        continue
                    store_rows.append(build_row(store, entry, stamp))
            except (OSError, ValueError, KeyError, TypeError, AttributeError) as error:
                parser.exit(1, f"Cannot read {path}: {error}\n")
            rows.extend(store_rows)
            found += 1
            loaded = True
            note = f" ({skipped} family-share skipped)" if skipped else ""
            print(f"{store}: {len(store_rows)} entries{note}")
            break
        if not loaded:
            if saw_file:
                print(f"{store}: no library data (not connected)", file=sys.stderr)
            else:
                print(f"Missing cache: {missing}", file=sys.stderr)
    if not found:
        parser.exit(1, "No supported library caches found.\n")
    if args.exclude_dlc:
        rows = [row for row in rows if row["is_dlc"] is not True]
    rows.sort(key=lambda r: (r["store"], str(r["title"] or "").casefold(), str(r["store_id"] or "")))
    args.output_dir.mkdir(parents=True, exist_ok=True)
    stem = "heroic_games" if args.exclude_dlc else "heroic_library"
    csv_path = args.output_dir / f"{stem}.csv"
    json_path = args.output_dir / f"{stem}.json"
    with csv_path.open("w", encoding="utf-8-sig", newline="") as file:
        writer = csv.DictWriter(file, fieldnames=FIELDS)
        writer.writeheader()
        writer.writerows(rows)
    json_path.write_text(json.dumps(rows, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"Wrote {len(rows)} entries to {csv_path} and {json_path}")

if __name__ == "__main__":
    main()
