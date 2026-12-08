// Server calls of the publish flow (api.yaml: adminValidateDraft, adminPublishMap,
// adminListVersions, adminUpdateVersionStatus).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../../api/client'
import type { components } from '../../../api/generated/schema'

export type AdminMap = components['schemas']['AdminMap']
export type MapVersion = components['schemas']['MapVersion']
export type ValidationReport = components['schemas']['ValidationReport']
export type ValidationIssue = components['schemas']['ValidationIssue']

const keys = {
  map: (mapId: string) => ['admin-map', mapId, 'publish'] as const,
  report: (mapId: string, etag: string) => ['admin-map', mapId, 'validation', etag] as const,
  versions: (mapId: string) => ['admin-map', mapId, 'versions'] as const,
}

/** The map and the ETag of its draft, which publishing sends back as If-Match. */
export function useMapForPublish(mapId: string) {
  return useQuery({
    queryKey: keys.map(mapId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/v1/admin/maps/{mapId}', {
        params: { path: { mapId } },
      })
      if (error) throw error
      return { map: data, etag: response.headers.get('ETag') ?? '' }
    },
  })
}

/** The server's full check of the saved draft; rerun whenever the draft's ETag changes. */
export function useValidation(mapId: string, etag: string | undefined) {
  return useQuery({
    queryKey: keys.report(mapId, etag ?? ''),
    enabled: etag !== undefined,
    queryFn: async () => {
      const { data, error } = await api.POST('/v1/admin/maps/{mapId}/validate', {
        params: { path: { mapId } },
      })
      if (error) throw error
      return data
    },
  })
}

export function useVersions(mapId: string) {
  return useQuery({
    queryKey: keys.versions(mapId),
    queryFn: async () => {
      const { data, error } = await api.GET('/v1/admin/maps/{mapId}/versions', {
        params: { path: { mapId } },
      })
      if (error) throw error
      return data.items
    },
  })
}

function useRefresh(mapId: string) {
  const qc = useQueryClient()
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ['admin-map', mapId] }),
      qc.invalidateQueries({ queryKey: ['admin-maps'] }),
    ])
}

export interface PublishInput {
  etag: string
  releaseNotes: string
  makeCurrent: boolean
}

export function usePublish(mapId: string) {
  const refresh = useRefresh(mapId)
  return useMutation({
    mutationFn: async ({ etag, releaseNotes, makeCurrent }: PublishInput) => {
      const { data, error } = await api.POST('/v1/admin/maps/{mapId}/publish', {
        params: { path: { mapId }, header: { 'If-Match': etag } },
        body: {
          make_current: makeCurrent,
          ...(releaseNotes.trim() ? { release_notes: releaseNotes.trim() } : {}),
        },
      })
      if (error) throw error
      return data
    },
    // A refused publish (the draft changed, a file is missing) also needs fresh data.
    onSettled: refresh,
  })
}

export function useSetVersionStatus(mapId: string) {
  const refresh = useRefresh(mapId)
  return useMutation({
    mutationFn: async (input: { version: number; status: 'current' | 'retired' }) => {
      const { data, error } = await api.PATCH('/v1/admin/maps/{mapId}/versions/{version}', {
        params: { path: { mapId, version: input.version } },
        body: { status: input.status },
      })
      if (error) throw error
      return data
    },
    onSettled: refresh,
  })
}
