#!/usr/bin/env python3
"""Export Steam library collections from the local Steam client.

The modern Steam desktop client stores collections in its cloud-storage JSON:

    <steam>/userdata/<account_id>/config/cloudstorage/cloud-storage-namespace-*.json

Each user collection entry's value is a JSON string with id, name, added and
removed app ids. This script writes the flat JSON accepted by Nisaba's Sync
page ("Steam Collections Import").
"""

import argparse
import glob
import json
import os
import sys
import time
from pathlib import Path

BUILTIN_COLLECTION_IDS = {"favorite", "hidden"}


def candidate_steam_dirs():
    home = Path.home()
    env_dir = os.environ.get("STEAM_DIR")
    candidates = []
    if env_dir:
        candidates.append(Path(env_dir))
    candidates += [
        home / ".steam" / "steam",
        home / ".steam" / "root",
        home / ".steam" / "debian-installation",
        home / ".local" / "share" / "Steam",
        home / ".var" / "app" / "com.valvesoftware.Steam" / ".local" / "share" / "Steam",
        home / ".var" / "app" / "com.valvesoftware.Steam" / "data" / "Steam",
        home / "snap" / "steam" / "common" / ".local" / "share" / "Steam",
        home / "Library" / "Application Support" / "Steam",
    ]
    seen = set()
    for path in candidates:
        try:
            resolved = path.expanduser().resolve()
        except OSError:
            continue
        key = str(resolved)
        if key in seen:
            continue
        seen.add(key)
        yield resolved


def find_steam_dir(explicit):
    if explicit:
        path = Path(explicit).expanduser().resolve()
        if (path / "userdata").is_dir():
            return path
        raise SystemExit(f"Steam directory not found or has no userdata/: {path}")
    for path in candidate_steam_dirs():
        if (path / "userdata").is_dir():
            return path
    raise SystemExit(
        "Could not locate a Steam install with userdata/. "
        "Pass --steam-dir /path/to/Steam or set STEAM_DIR."
    )


def account_dirs(steam_dir):
    userdata = steam_dir / "userdata"
    if not userdata.is_dir():
        return []
    return [p for p in userdata.iterdir() if p.is_dir() and p.name.isdigit()]


def namespace_files(account_dir):
    cloud = account_dir / "config" / "cloudstorage"
    if not cloud.is_dir():
        return []
    files = list(cloud.glob("cloud-storage-namespace-*.json"))
    return sorted(files, key=lambda p: p.stat().st_mtime, reverse=True)


def pick_account(steam_dir, explicit_user):
    accounts = account_dirs(steam_dir)
    if not accounts:
        raise SystemExit(f"No Steam userdata accounts found under {steam_dir / 'userdata'}")

    if explicit_user:
        wanted = str(explicit_user).strip()
        if wanted.isdigit() and len(wanted) == 17 and wanted.startswith("7656"):
            wanted = str(int(wanted) - 76561197960265728)
        for acc in accounts:
            if acc.name == wanted:
                return acc
        raise SystemExit(f"Steam account {explicit_user} not found under {steam_dir / 'userdata'}")

    with_data = []
    for acc in accounts:
        files = namespace_files(acc)
        if files:
            with_data.append((files[0].stat().st_mtime, acc))
    if not with_data:
        raise SystemExit(f"No cloud-storage namespace files found for accounts in {steam_dir / 'userdata'}")
    with_data.sort(reverse=True)
    return with_data[0][1]


def read_collection_entries(account_dir):
    """Return the latest non-deleted entry per user-collections.* key."""
    entries = {}
    for path in namespace_files(account_dir):
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if not isinstance(data, list):
            continue
        for item in data:
            if not isinstance(item, list) or len(item) < 2:
                continue
            key, entry = item[0], item[1]
            if not isinstance(key, str) or not key.startswith("user-collections."):
                continue
            if not isinstance(entry, dict):
                continue
            if entry.get("is_deleted"):
                entries.pop(key, None)
                continue
            prev = entries.get(key)
            if prev is None or int(entry.get("timestamp") or 0) >= int(prev.get("timestamp") or 0):
                entries[key] = entry
    return entries


def parse_entry(key, entry):
    raw = entry.get("value")
    if raw is None:
        return None
    try:
        obj = json.loads(raw) if isinstance(raw, str) else raw
    except json.JSONDecodeError:
        return None
    if not isinstance(obj, dict):
        return None

    collection_id = str(obj.get("id") or key[len("user-collections."):]).strip()
    name = str(obj.get("name") or "").strip()
    if not collection_id or not name:
        return None
    if collection_id in BUILTIN_COLLECTION_IDS:
        return None
    # Dynamic collections are computed by the Steam client and carry no fixed
    # membership list to import.
    if obj.get("filterSpec"):
        return {"dynamic": True, "name": name}

    removed = set()
    for value in obj.get("removed") or []:
        try:
            removed.add(int(value))
        except (TypeError, ValueError):
            pass

    apps = []
    seen = set()
    for value in obj.get("added") or []:
        try:
            app_id = int(value)
        except (TypeError, ValueError):
            continue
        if app_id in removed or app_id in seen:
            continue
        seen.add(app_id)
        apps.append(app_id)
    return {"id": collection_id, "name": name, "apps": apps}


def main():
    parser = argparse.ArgumentParser(description="Export Steam library collections to JSON for Nisaba.")
    parser.add_argument("--steam-dir", help="Steam installation directory (default: auto-detect)")
    parser.add_argument("--user", help="Steam account id (e.g. 77428644) or SteamID64")
    parser.add_argument("--out", "-o", default="steam_collections.json",
                        help="Output JSON path (default: steam_collections.json)")
    args = parser.parse_args()

    steam_dir = find_steam_dir(args.steam_dir)
    account_dir = pick_account(steam_dir, args.user)
    entries = read_collection_entries(account_dir)

    collections = []
    skipped_dynamic = []
    for key, entry in entries.items():
        parsed = parse_entry(key, entry)
        if parsed is None:
            continue
        if parsed.get("dynamic"):
            skipped_dynamic.append(parsed["name"])
            continue
        collections.append(parsed)

    collections.sort(key=lambda c: (c["name"].lower(), c["name"]))
    payload = {
        "source": "steam",
        "account_id": account_dir.name,
        "exported_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "collections": collections,
    }

    out_path = Path(args.out).expanduser()
    out_path.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")

    memberships = sum(len(c["apps"]) for c in collections)
    print(f"Exported {len(collections)} collections ({memberships} memberships) to {out_path}")
    if skipped_dynamic:
        print("Skipped dynamic collections (membership is computed in Steam): " + ", ".join(skipped_dynamic),
              file=sys.stderr)


if __name__ == "__main__":
    main()
