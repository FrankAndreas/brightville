import type { Place } from './outfits'

// How her wobbly character looks: chosen on the first visit, free, and changed again in the wardrobe.
// The server takes exactly these choices (backend/internal/wardrobe/wardrobe.go, LookOptions).

export type HairStyle = 'none' | 'spiky' | 'ponytail' | 'buns' | 'curly' | 'short' | 'messy'
export type Glasses = 'none' | 'round' | 'star' | 'heart' | 'sunglasses' | 'square'

export interface Look {
  body: string
  hair: HairStyle
  hairColor: string
  glasses: Glasses
}

/** What she looks like and what she wears: what the character is built from */
export interface Dress {
  look: Look
  worn: Partial<Record<Place, string>>
}

/** Today's orange first */
export const BODY_COLORS = ['#ff9a3c', '#4f8fe8', '#4bd37b', '#e86fb0', '#a58bf0', '#f2c230', '#3cc8c8', '#ff6b6b']
export const HAIR_STYLES: HairStyle[] = ['none', 'spiky', 'ponytail', 'buns', 'curly', 'short', 'messy']
/** Brown, black, blond, red, blue, pink */
export const HAIR_COLORS = ['#6b3b1f', '#222222', '#f2c94c', '#d4572a', '#4f8fe8', '#ff8fc8']
export const GLASSES: Glasses[] = ['none', 'round', 'star', 'heart', 'sunglasses', 'square']

/** The character before she chose: today's orange blob */
export const DEFAULT_LOOK: Look = { body: BODY_COLORS[0], hair: 'none', hairColor: HAIR_COLORS[0], glasses: 'none' }

const OPTIONS: Record<keyof Look, readonly string[]> = {
  body: BODY_COLORS,
  hair: HAIR_STYLES,
  hairColor: HAIR_COLORS,
  glasses: GLASSES,
}

export function isLook(x: unknown): x is Look {
  if (typeof x !== 'object' || x === null) return false
  const keys = Object.keys(x)
  const wanted = Object.keys(OPTIONS)
  if (keys.length !== wanted.length || !wanted.every(k => keys.includes(k))) return false
  return wanted.every(k => OPTIONS[k as keyof Look].includes((x as Record<string, unknown>)[k] as string))
}

/**
 * A look as far as this page knows it: a choice it doesn't know (saved by a newer page) becomes the plain one, the rest
 * is kept. Null when it isn't a look at all.
 */
export function knownLook(x: unknown): Look | null {
  if (typeof x !== 'object' || x === null) return null
  const keys = Object.keys(OPTIONS) as (keyof Look)[]
  const raw = x as Record<string, unknown>
  if (!keys.every(k => typeof raw[k] === 'string')) return null
  const out = { ...DEFAULT_LOOK }
  for (const k of keys) if (OPTIONS[k].includes(raw[k] as string)) (out as Record<string, string>)[k] = raw[k] as string
  return out
}

/** For a child who doesn't want to choose: the 🎲 */
export function randomLook(rnd: () => number = Math.random): Look {
  const pick = <T,>(list: readonly T[]) => list[Math.min(list.length - 1, Math.floor(rnd() * list.length))]
  return { body: pick(BODY_COLORS), hair: pick(HAIR_STYLES), hairColor: pick(HAIR_COLORS), glasses: pick(GLASSES) }
}
