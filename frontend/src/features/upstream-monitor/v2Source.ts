import type { MonitorCoverage, MonitorDimensions, MonitorErrorRow, MonitorFilter, MonitorMatrixGroupBy, MonitorMatrixResponse, MonitorModelRow, MonitorSnapshot, MonitorUserRow } from '@/api/channelMonitorV2'

export interface V2MonitorSource {
  dimensions(filter: MonitorFilter, signal: AbortSignal): Promise<MonitorDimensions>
  snapshot(filter: MonitorFilter, signal: AbortSignal): Promise<MonitorSnapshot>
  matrix(filter: MonitorFilter, groupBy: MonitorMatrixGroupBy, signal: AbortSignal): Promise<MonitorMatrixResponse>
  models(filter: MonitorFilter, signal: AbortSignal): Promise<{ coverage: MonitorCoverage; items: MonitorModelRow[] }>
  errors(filter: MonitorFilter, signal: AbortSignal): Promise<{ coverage: MonitorCoverage; items: MonitorErrorRow[] }>
  users(filter: MonitorFilter, signal: AbortSignal): Promise<{ coverage: MonitorCoverage; items: MonitorUserRow[] }>
}
