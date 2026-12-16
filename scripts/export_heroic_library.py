#!/usr/bin/env python3
"""Export Heroic's existing local library cache without running Heroic."""
import argparse
import csv
import json
from pathlib import Path
import sys

STORES = (
    ("Epic Games", "legendary_library.json", "library"),
    ("GOG", "gog_library.json", "games"),
    ("Amazon Games", "nile_library.json", "library"),
)
FIELDS = (
    "store", "title", "store_id", "namespace", "developer", "is_dlc",
    "is_installed", "is_mac_native", "is_linux_native", "store_url",
    "cache_timestamp",
)

def boolean_or_none(value):
    return value if isinstance(value, bool) else None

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
    for store, filename, key in STORES:
        path = args.heroic_dir / "store_cache" / filename
        if not path.exists():
            print(f"Missing cache: {path}", file=sys.stderr)
            continue
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
            entries = data[key]
            if not isinstance(entries, list) or not all(isinstance(e, dict) for e in entries):
                raise ValueError(f"{key} must be a list of objects")
            stamp = (data.get("__timestamp") or {}).get(key)
            for entry in entries:
                install = entry.get("install") or {}
                extra = entry.get("extra") or {}
                rows.append({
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
                })
            found += 1
            print(f"{store}: {len(entries)} entries")
        except (OSError, ValueError, KeyError, TypeError, AttributeError) as error:
            parser.exit(1, f"Cannot read {path}: {error}\n")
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
