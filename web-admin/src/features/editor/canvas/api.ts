import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../../api/client'
import type { components } from '../../../api/generated/schema'
import type { Draft } from './types'

export type AdminMap = components['schemas']['AdminMap']
export type ValidationReport = components['schemas']['ValidationReport']

/** The map with its draft and the ETag that a save must send back as If-Match. */
export function useEditableMap(mapId: string) {
  return useQuery({
    queryKey: ['admin-map', mapId, 'editable'],
    // A background refetch would replace the draft under the editor's unsaved edits.
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/v1/admin/maps/{mapId}', {
        params: { path: { mapId } },
      })
      if (error) throw error
      return { map: data, etag: response.headers.get('ETag') ?? '' }
    },
  })
}

export interface SaveResult {
  etag: string
  savedAt: string
  validation: ValidationReport
}

export function useSaveDraft(mapId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ draft, etag }: { draft: Draft; etag: string }): Promise<SaveResult> => {
      const { data, error, response } = await api.PUT('/v1/admin/maps/{mapId}/draft', {
        params: { path: { mapId }, header: { 'If-Match': etag } },
        body: draft,
      })
      if (error) throw error
      return {
        etag: response.headers.get('ETag') ?? etag,
        savedAt: data.saved_at,
        validation: data.validation,
      }
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin-maps'] }),
  })
}
