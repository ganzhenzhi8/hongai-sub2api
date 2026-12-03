import { apiClient } from '../client'
export interface RoutingAccount {
  id:number; name:string; source:string; eligible:boolean; reason:string; samples:number; failure_rate:number|null; ttft_ms:number|null; degraded:boolean; concurrency:number
  load:{ CurrentConcurrency:number; WaitingCount:number; LoadRate:number }|null
}
export interface RoutingEvent {
  id:number; time:string; group_id:number; user_id:number; account_id:number; account_name:string; model:string; pool:string; mode:string; strategy:string; layer:string; outcome:string; latency_ms:number; candidates:number
  observation:{ original_account_id:number; proposed_account_id:number; ranks:{account_id:number;score:number;samples:number;failure_rate:number;degraded:boolean}[]|null }
}
export interface RoutingDiagnostics {
  accounts:RoutingAccount[]; events:RoutingEvent[]; total:number; page:number; pool:string; user_id:number; generated_at:string; advanced_enabled:boolean; load_available:boolean
}
export async function get(groupId:number,params:{user_id?:number;account_id?:number;model?:string;since?:string;page?:number},signal?:AbortSignal) {
  return (await apiClient.get<RoutingDiagnostics>(`/admin/groups/${groupId}/routing-diagnostics`,{params,signal})).data
}
