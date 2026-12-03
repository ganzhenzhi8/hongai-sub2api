import { apiClient } from '@/api/client'
export interface DisplayOrder { group_ids: number[]; monitor_ids: number[] }
export interface ErrorEvent { group_id: number; group_name: string; account_id: number; account_name: string; model: string; category: string; status_code: number; upstream_status_code: number; message: string; count: number }
export async function getDisplayOrder(): Promise<DisplayOrder> { return (await apiClient.get<DisplayOrder>('/admin/traffic-monitor-v2/display-order')).data }
export async function saveDisplayOrder(value: DisplayOrder): Promise<DisplayOrder> { return (await apiClient.put<DisplayOrder>('/admin/traffic-monitor-v2/display-order', value)).data }
export async function getErrorEvents(start: string, end: string, signal?: AbortSignal) { return (await apiClient.get<{ items: ErrorEvent[]; truncated: boolean; start: string; end: string }>('/admin/traffic-monitor-v2/error-events', { params: { start, end }, signal })).data }
export interface ProbeMetric { total: number; success: number; slow: number; latency_samples: number; p50_ms: number | null; p90_ms: number | null; avg_ms: number | null; first_token_avg_ms?: number | null; first_token_p50_ms?: number | null; first_token_p90_ms?: number | null; tokens_per_second?: number | null; cache_rate?: number | null }
export interface ProbeBucket extends ProbeMetric { bucket_start: string; data_source?: string }
export interface ProbeRow { id: number; account_id?: number; data_source?: string; name: string; provider: string; model: string; enabled: boolean; metric: ProbeMetric; buckets: ProbeBucket[] }
export interface ProbeError { monitor_id: number; model: string; status: string; message: string; count: number; bucket_start?: string }
export interface ProbeDashboard { start: string; end: string; local_start?: string; bucket_seconds: number; items: ProbeRow[]; errors: ProbeError[]; local_items?: ProbeRow[]; local_errors?: ProbeError[]; errors_truncated: boolean }
export async function getUpstreamProbeDashboard(start: string, end: string, signal?: AbortSignal) { return (await apiClient.get<ProbeDashboard>('/admin/traffic-monitor-v2/upstream-probes', { params: { start, end }, signal })).data }
export function inDisplayOrder<T>(items: T[], ids: number[], id: (item: T) => number): T[] {
  const positions = new Map(ids.map((value, index) => [value, index]))
  return [...items].sort((a, b) => (positions.get(id(a)) ?? Number.MAX_SAFE_INTEGER) - (positions.get(id(b)) ?? Number.MAX_SAFE_INTEGER))
}
