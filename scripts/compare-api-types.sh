#!/usr/bin/env bash
# Holds both backends' answers against the frontend's types: the contract check (KEEP=<folder>) keeps the answers it got
# from each backend to the typed calls of src/services/api.ts (types-python.json, types-go.json); this turns each into a
# TypeScript file where every answer is declared with the type the frontend gives it, and has the frontend's own `tsc` check
# them. Brightville's types are written by hand (there is no generated apiSchema), so this is what "identical types" means:
# no field missing, no undeclared field, no other type of value, from either backend.
#   KEEP=/some/folder scripts/contract-check.sh; scripts/compare-api-types.sh /some/folder
set -euo pipefail
cd "$(dirname "$0")/.."
folder="${1:?usage: $0 <the KEEP folder of the contract check>}"
python="${PYTHON:-venv/bin/python}"
tmp="$(mktemp -d "$PWD/.api-types.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' '{ "extends": "../tsconfig.json", "compilerOptions": { "noUnusedLocals": false, "types": [] }, "include": ["./*.ts"] }' >"$tmp/tsconfig.json"
status=0
for side in python go; do
    "$python" -I scripts/api_types_ts.py "$folder/types-$side.json" "$tmp/$side.ts"
done
if npx --no-install tsc --noEmit -p "$tmp/tsconfig.json"; then
    echo "Both backends answers fit the frontend types (src/services/api.ts)."
else
    status=1
fi
exit "$status"
