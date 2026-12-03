import { apiClient } from '../client'

export type GroupRoutingMode = 'original' | 'observe' | 'active'
export type GroupRoutingStrategy = 'reliability' | 'latency' | 'cost_balanced'
export interface GroupRoutingPolicy {
  group_id: number
  mode: GroupRoutingMode
  strategy: GroupRoutingStrategy
  revision: number
  updated_at: string
  advanced_scheduler_enabled: boolean
  scope: 'openai_text'
}
export async function get(groupId: number, signal?: AbortSignal) {
  return (await apiClient.get<GroupRoutingPolicy>(`/admin/groups/${groupId}/routing-policy`, { signal })).data
}
export async function save(groupId: number, policy: Pick<GroupRoutingPolicy, 'mode' | 'strategy' | 'revision'>) {
  return (await apiClient.put<GroupRoutingPolicy>(`/admin/groups/${groupId}/routing-policy`, policy)).data
}
