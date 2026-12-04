import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'

/** Shows whether the API (and its database) is reachable. */
export function HomePage() {
  const health = useQuery({
    queryKey: ['healthz'],
    queryFn: async () => {
      const { data, error } = await api.GET('/healthz')
      if (error) throw new Error(error.detail ?? error.title)
      return data
    },
  })

  return (
    <section>
      <h1>Status</h1>
      {health.isPending && <p>Checking the API…</p>}
      {health.isError && (
        <p role="alert" className="bad">
          API unreachable: {health.error.message}. Start it with <code>make backend-run</code>.
        </p>
      )}
      {health.isSuccess && (
        <p className="good">
          API is up (version {health.data.version ?? 'unknown'}), database{' '}
          {health.data.checks?.database ?? 'unknown'}.
        </p>
      )}
    </section>
  )
}
