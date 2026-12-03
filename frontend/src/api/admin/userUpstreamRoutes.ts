import { apiClient } from '../client'

export interface UserUpstreamRoute {
  id: number
  group_id: number
  user_id: number
  user_email?: string
  account_ids: number[]
  account_names?: Record<number, string>
  enabled: boolean
  allow_paused_accounts?: boolean
  revision: number
  updated_at: string
}

const path = (groupId: number) => `/admin/groups/${groupId}/user-upstream-routes`

export async function list(groupId: number, signal?: AbortSignal) {
  const response = await apiClient.get<UserUpstreamRoute[]>(path(groupId), { signal })
  return {
    rules: response.data,
    supportsSameGroupAccounts: response.headers['x-user-upstream-same-group'] === 'true',
    supportsPausedAccounts: response.headers['x-user-upstream-allow-paused'] === 'true',
  }
}

export async function save(groupId: number, userId: number, rule: Pick<UserUpstreamRoute, 'account_ids' | 'enabled' | 'revision' | 'allow_paused_accounts'>) {
  return (await apiClient.put<UserUpstreamRoute>(`${path(groupId)}/${userId}`, rule)).data
}

export async function remove(groupId: number, userId: number, revision: number) {
  await apiClient.delete(`${path(groupId)}/${userId}`, { params: { revision } })
}
