import type { DoorState, Level } from '@/core/access'
import type { StopId } from './districts/types'

// What each place on the map is, one line in German, for the tooltip a pointer shows over its picture (a mouse, or the
// TV remote's pointer; a finger rides there at once and never sees it). For the parents and an older child who reads:
// she rides by the pictures.

/** Each building's line; `oberstufe` where it is something else there (left out: the same) */
const BUILDINGS: Record<string, { kindergarten: string; oberstufe?: string }> = {
  school: { kindergarten: 'Zählen und Rechnen: fünf Aufgaben auf deiner Stufe.', oberstufe: 'Wörter lernen auf Englisch oder Französisch, mit eigenen Listen.' },
  reimhaus: { kindergarten: 'Reimen, gleiche Anfänge hören und Silben trommeln.', oberstufe: 'Hören: kurze Szenen auf Englisch oder Französisch, dann eine Frage.' },
  muster: { kindergarten: 'Muster weiterlegen, sortieren und Lücken finden.', oberstufe: 'Grammatik üben auf Englisch oder Französisch.' },
  kalender: { kindergarten: 'Tageszeiten, Wochentage, Jahreszeiten und die Uhr.', oberstufe: 'Daten und Uhrzeiten auf Englisch oder Französisch.' },
  spielwelt: { kindergarten: 'Dinge finden und hinlegen: auf, unter, neben, hinter … dann frei spielen.', oberstufe: 'Dinge finden und hinlegen, auf Englisch oder Französisch.' },
  trommelhaus: { kindergarten: 'Rhythmus: den Takt halten, schnell und langsam, laut und leise, mit Trommeln oder Klatschen.', oberstufe: 'Sprechen: Wörter und Sätze nachsprechen und übersetzen.' },
  schreiben: { kindergarten: 'Buchstaben und eigene Wörter nachfahren.', oberstufe: 'Diktat: die eigenen Wörter hören und schreiben.' },
  yoga: { kindergarten: 'Drei Tierposen halten, die Kamera schaut zu.', oberstufe: 'Posen halten, ein Coach erklärt sie auf Englisch oder Französisch.' },
  unterschiede: { kindergarten: 'Zehn Unterschiede zwischen zwei Bildern finden.' },
  bibliothek: { kindergarten: 'Eine Geschichte hören, dann drei Fragen mit Bildern.', oberstufe: 'Kurze Texte lesen auf Englisch oder Französisch, dann vier Fragen.' },
  farblabor: { kindergarten: 'Zwei Farben mischen: welche Farbe gibt das?' },
  huepfhalle: { kindergarten: 'Hampelmann, Hüpfen und Kniebeugen: die Kamera zählt mit.', oberstufe: 'Workout mit Coach auf Englisch oder Französisch, die Kamera zählt mit.' },
  tanzsaal: { kindergarten: 'Die Armbewegungen der Tänzerin nachtanzen.', oberstufe: '«Simon says» / «Jacques a dit» mit den Armen, mit Fallen.' },
  ausmalen: { kindergarten: 'Ein Malbild aussuchen und die Flächen antippen.' },
  malen: { kindergarten: 'Frei malen; die Bilder werden aufbewahrt.' },
  arcade: { kindergarten: 'Memory mit sechs Tierpaaren.', oberstufe: 'Wörter-Memory: Englisch oder Französisch und Deutsch.' },
  schlange: { kindergarten: 'Die Schlange sammelt Schätze, bis sie sich selbst beisst.' },
  bonbonjagd: { kindergarten: 'Im Labyrinth alle Bonbons sammeln, ohne erwischt zu werden.' },
  flatterflug: { kindergarten: 'Durch die Lücken zwischen den Wolken flattern.' },
  kino: { kindergarten: 'Ein Film, den die Eltern ausgesucht haben.', oberstufe: 'Ein Film aus der eigenen Liste.' },
  haus: { kindergarten: 'Das eigene Zimmer: Tagebuch, Stickerheft, Pokale, Kleiderschrank und Möbel.' },
  laden: { kindergarten: 'Kleider und Zubehör für die eigene Figur.' },
  moebel: { kindergarten: 'Möbel für das eigene Zimmer.' },
}

const STOPS: Record<StopId, string> = {
  platz: 'Der Platz mitten in der Stadt.',
  bauernhof: 'Kühe, Schafe, Hühner und ein Traktor.',
  wald: 'Der Wald mit den Rehen auf der Lichtung.',
  werkstatt: 'Der Werkhof mit seinen Schuppen.',
}

/** What the building is, at this level; null when it has nothing there yet (its door says "Bald") or isn't known */
export function aboutBuilding(id: string, level: Level, state?: DoorState): string | null {
  const about = BUILDINGS[id]
  if (!about || state === 'soon') return null
  return (level === 'oberstufe' && about.oberstufe) || about.kindergarten
}

export function aboutStop(id: StopId): string {
  return STOPS[id]
}

/** Why the door is shut now, one line; null when it's open */
export function whyClosed(state: DoorState | 'stop', cost?: number): string | null {
  switch (state) {
    case 'locked': return '🔒 Erst nach dem Lernen von heute.'
    case 'timeUp': return '🌙 Für heute genug gespielt.'
    case 'poor': return `⭐ Kostet ${cost ?? 0} Sterne.`
    case 'soon': return 'Bald: hier gibt es noch nichts für deine Stufe.'
    default: return null
  }
}

/** Every building id with a line, for the test that none is forgotten */
export const ABOUT_IDS = Object.keys(BUILDINGS)
