import { describe, expect, it } from 'vitest'
import { BUILDINGS } from '@/buildings/registry'
import { ABOUT_IDS, aboutBuilding, aboutStop, whyClosed } from './mapAbout'
import { STOPS } from './map'

describe('mapAbout', () => {
  it('has a line for every building and every stop', () => {
    for (const b of BUILDINGS) expect(ABOUT_IDS, b.id).toContain(b.id)
    for (const s of STOPS) expect(aboutStop(s.id)).toBeTruthy()
  })

  it("says what a building is at the child's level", () => {
    expect(aboutBuilding('school', 'kindergarten')).toContain('Rechnen')
    expect(aboutBuilding('school', 'oberstufe')).toContain('Englisch')
    // The same at both levels where nothing differs
    expect(aboutBuilding('schlange', 'oberstufe')).toBe(aboutBuilding('schlange', 'kindergarten'))
  })

  it('says nothing about a building with nothing for the level yet, only that it comes', () => {
    expect(aboutBuilding('farblabor', 'oberstufe', 'soon')).toBeNull()
    expect(whyClosed('soon')).toContain('Bald')
  })

  it('says why a door is shut, and nothing when it is open', () => {
    expect(whyClosed('poor', 3)).toBe('⭐ Kostet 3 Sterne.')
    expect(whyClosed('timeUp')).toContain('genug gespielt')
    expect(whyClosed('open')).toBeNull()
    expect(whyClosed('stop')).toBeNull()
  })
})
