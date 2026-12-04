import { useParams } from 'react-router'

// Placeholders so routes exist; W2 builds the list, W3/W4 the editor.

export function MapsPage() {
  return (
    <section>
      <h1>Maps</h1>
      <p>The map list arrives with admin sign-in (W2).</p>
    </section>
  )
}

export function MapEditorPage() {
  const { mapId } = useParams()
  return (
    <section>
      <h1>{mapId}</h1>
      <p>The map editor arrives in W3.</p>
    </section>
  )
}
