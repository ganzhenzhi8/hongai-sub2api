import { apiClient } from '../client'
export interface DispatchWindow { start: string; end: string }
export interface DispatchPolicy {
  group_id?: number; user_id?: number
  account_id: number
  target_type?: 'account' | 'group'
  target_group_id?: number
  include_dedicated?: boolean
  revision: number; updated_at: string
  schedule: {
    enabled: boolean; timezone: string; start: string; end: string
    windows?: DispatchWindow[]
    weekdays?: number[]
  }
  health: {
    mode: 'off'|'observe'|'active'; models: string[]
    window_minutes: number; min_samples: number; min_success_rate: number
    recover_min_success_rate?: number
    bad_seconds: number; cooldown_seconds: number; recovery_probes: number
    recovery_api_mode: 'responses'|'chat_completions'
  }
}
export interface DispatchState {phase: string; reason: string; samples: number; success: number; updated_at: number; next_probe_at: number; probe_successes: number}
export interface DispatchView {policy: DispatchPolicy; states: Record<string,DispatchState>; events: (DispatchState & {model: string})[]; schedule_allowed: boolean; runtime_available: boolean}
export async function get(id: number, signal?: AbortSignal) {return (await apiClient.get<DispatchView>(`/admin/accounts/${id}/dispatch-policy`,{signal})).data}
export async function save(policy: DispatchPolicy) {return (await apiClient.put<DispatchView>(`/admin/accounts/${policy.account_id}/dispatch-policy`,policy)).data}
export async function getGroup(groupId: number, signal?: AbortSignal) {return (await apiClient.get<DispatchView>(`/admin/groups/${groupId}/dispatch-policy`,{signal})).data}
export async function saveGroup(policy: DispatchPolicy) {return (await apiClient.put<DispatchView>(`/admin/groups/${policy.target_group_id}/dispatch-policy`,policy)).data}
export async function getScoped(id: number, groupId: number, userId: number, signal?: AbortSignal) {return (await apiClient.get<DispatchView>(`/admin/groups/${groupId}/user-upstream-routes/${userId}/accounts/${id}/dispatch-policy`,{signal})).data}
export async function saveScoped(policy: DispatchPolicy) {return (await apiClient.put<DispatchView>(`/admin/groups/${policy.group_id}/user-upstream-routes/${policy.user_id}/accounts/${policy.account_id}/dispatch-policy`,policy)).data}
