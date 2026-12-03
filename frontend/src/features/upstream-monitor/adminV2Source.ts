import * as api from '@/api/channelMonitorV2'
import type { V2MonitorSource } from './v2Source'

// Explicit admin scope; this adapter only reads the existing V2 aggregates.
export const adminV2Source: V2MonitorSource = {
  dimensions: (filter, signal) => api.getDimensions(filter, 'admin-traffic', signal),
  snapshot: (filter, signal) => api.getSnapshot(filter, 'admin-traffic', signal),
  matrix: (filter, groupBy, signal) => api.getMatrix(filter, groupBy, 'admin-traffic', signal),
  models: (filter, signal) => api.getModels(filter, 'admin-traffic', signal),
  errors: (filter, signal) => api.getErrors(filter, 'admin-traffic', signal),
  users: (filter, signal) => api.getUsers(filter, 'admin-traffic', signal),
}
