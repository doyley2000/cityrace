import seed from '../../../../docs/seed-maps/nyc-midtown-to-the-park.json'
import type { Draft } from '../editor/canvas/types'
import {
  assetsOf,
  formatBytes,
  mimeOf,
  missingAssetIds,
  newAssetId,
  removeAsset,
  slug,
  unusedAssets,
  upsertAsset,
  usedAssetIds,
} from './manifest'
import { refusal, sha256Hex } from './upload'

const doc: Draft = {
  map: { cover_asset_id: 'cover' },
  assets: [
    { id: 'cover', kind: 'image' },
    { id: 'audio-intro', kind: 'audio' },
    { id: 'audio-old', kind: 'audio' },
  ],
  stops: [
    {
      id: 'a',
      arrival_cards: [{ type: 'audio', asset_id: 'audio-intro' }],
      challenge: { type: 'photo', reference_asset_id: 'photo-ref' },
    },
  ],
}

describe('asset manifest', () => {
  it('finds the assets a draft uses, the unused ones and the missing ones', () => {
    expect([...usedAssetIds(doc)].sort()).toEqual(['audio-intro', 'cover', 'photo-ref'])
    expect(unusedAssets(doc).map((a) => a.id)).toEqual(['audio-old'])
    expect(missingAssetIds(doc)).toEqual(['photo-ref'])
    expect(usedAssetIds({ x: { some_asset_ids: ['one', 'two'] } } as Draft)).toEqual(
      new Set(['one', 'two']),
    )
  })

  it('agrees with the seed map: everything used is in the manifest', () => {
    expect(missingAssetIds(seed as unknown as Draft)).toEqual([])
  })

  it('adds, replaces and removes entries', () => {
    let d = upsertAsset({}, { id: 'audio-a', kind: 'audio', bytes: 1 })
    d = upsertAsset(d, { id: 'audio-b', kind: 'audio' })
    d = upsertAsset(d, { id: 'audio-a', kind: 'audio', bytes: 2 })
    expect(assetsOf(d)).toEqual([
      { id: 'audio-a', kind: 'audio', bytes: 2 },
      { id: 'audio-b', kind: 'audio' },
    ])
    expect(removeAsset(d, 'nope')).toBe(d)
    expect(assetsOf(removeAsset(d, 'audio-a')).map((a) => a.id)).toEqual(['audio-b'])
  })

  it('names new uploads after the file, numbering clashes', () => {
    expect(slug('Grand Central — Intro (final).m4a')).toBe('grand-central-intro-final')
    expect(slug('Ünïcödé.mp3')).toBe('unicode')
    expect(newAssetId(doc, 'audio', 'Intro.m4a')).toBe('audio-intro-2')
    expect(newAssetId(upsertAsset(doc, { id: 'audio-intro-2' }), 'audio', 'intro.mp3')).toBe(
      'audio-intro-3',
    )
    expect(newAssetId(doc, 'image', '???.png')).toBe('image-file')
    expect(newAssetId(doc, 'image', `${'a'.repeat(80)}.png`)).toHaveLength(46)
  })

  it('works out the media type from the browser type or the extension', () => {
    expect(mimeOf({ type: 'audio/x-m4a', name: 'a.m4a' })).toBe('audio/mp4')
    expect(mimeOf({ type: 'audio/mp3', name: 'a.mp3' })).toBe('audio/mpeg')
    expect(mimeOf({ type: 'image/jpg', name: 'a.jpg' })).toBe('image/jpeg')
    expect(mimeOf({ type: 'image/webp', name: 'a' })).toBe('image/webp')
    expect(mimeOf({ type: '', name: 'Clip.M4A' })).toBe('audio/mp4')
    expect(mimeOf({ type: '', name: 'notes' })).toBe('')
  })

  it('formats sizes', () => {
    expect(formatBytes(undefined)).toBe('')
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(20480)).toBe('20 KB')
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB')
  })
})

describe('upload checks', () => {
  const file = (name: string, type: string, size: number) => {
    const f = new File(['x'], name, { type })
    Object.defineProperty(f, 'size', { value: size })
    return f
  }

  it('refuses the wrong type, empty files and files over the limit', () => {
    expect(refusal('audio', file('a.m4a', 'audio/x-m4a', 1000))).toBeNull()
    expect(refusal('audio', file('a.wav', 'audio/wav', 1000))).toBe('Choose an M4A or MP3 file.')
    expect(refusal('image', file('a.gif', 'image/gif', 1000))).toBe(
      'Choose a JPEG, PNG or WebP image.',
    )
    expect(refusal('image', file('a.png', 'image/png', 0))).toBe('That file is empty.')
    expect(refusal('image', file('a.png', 'image/png', 11 * 1024 * 1024))).toBe(
      'That file is 11.0 MB; the limit is 10.0 MB.',
    )
  })

  it('hashes file bytes as lowercase hex', async () => {
    expect(await sha256Hex(new Blob(['abc']))).toBe(
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
    )
  })
})
