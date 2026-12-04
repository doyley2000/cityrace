import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { components } from '../../api/generated/schema'

export type MapSummary = components['schemas']['AdminMapSummary']

const PAGE = 25

export function useMapList(q: string) {
  return useInfiniteQuery({
    queryKey: ['admin-maps', q],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error } = await api.GET('/v1/admin/maps', {
        params: { query: { q: q || undefined, cursor: pageParam, limit: PAGE } },
      })
      if (error) throw error
      return data
    },
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  })
}

export function useMap(mapId: string) {
  return useQuery({
    queryKey: ['admin-map', mapId],
    queryFn: async () => {
      const { data, error } = await api.GET('/v1/admin/maps/{mapId}', {
        params: { path: { mapId } },
      })
      if (error) throw error
      return data
    },
  })
}

export function useCreateMap() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (mapId: string) => {
      const { data, error } = await api.POST('/v1/admin/maps', { body: { map_id: mapId } })
      if (error) throw error
      return data
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin-maps'] }),
  })
}

export function useArchiveMap() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (mapId: string) => {
      const { error } = await api.DELETE('/v1/admin/maps/{mapId}', {
        params: { path: { mapId } },
      })
      if (error) throw error
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin-maps'] }),
  })
}
