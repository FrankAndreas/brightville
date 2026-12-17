"""Writes a TypeScript file that gives each answer one backend captured (state/types-<backend>.json, by the contract check)
the type src/services/api.ts says it has. `tsc` then fails where a field is missing, one more than declared is there (an
object literal's excess property), or a value has another type. Usage: api_types_ts.py <types.json> <out.ts>"""

import json
import sys

captured = json.load(open(sys.argv[1]))
lines = [
    "import type { Me, ServerState, PlayerRow, StickerRow, Film, PaintingRow, WardrobeState, RoomState, WritingState, SchoolState,",
    "  VocabState, ListenState, SpeakState, GrammarState, ReadingState, DatesState } from '@/services/api'",
    "import type { LogDay } from '@/core/diary'",
    "import type { VocabList } from '@/core/vocab/types'",
    "",
]
for i, item in enumerate(captured):
    if item["status"] != 200:
        raise SystemExit(f"{item['route']} answered {item['status']}: {str(item['body'])[:200]}")
    lines.append(f"// {item['route']}")
    lines.append(f"export const a{i}: {item['type']} = {json.dumps(item['body'], ensure_ascii=False)}")
open(sys.argv[2], "w").write("\n".join(lines) + "\n")
print(f"{len(captured)} answers written to {sys.argv[2]}")
