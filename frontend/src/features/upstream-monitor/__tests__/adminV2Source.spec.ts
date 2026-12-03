import { describe, expect, it, vi } from 'vitest'
const api = vi.hoisted(() => ({ getDimensions: vi.fn(), getSnapshot: vi.fn(), getMatrix: vi.fn(), getModels: vi.fn(), getErrors: vi.fn(), getUsers: vi.fn() }))
vi.mock('@/api/channelMonitorV2', () => api)
import { adminV2Source } from '../adminV2Source'

describe('admin-only V2 source', () => {
  it('scopes every read to existing admin endpoints with cancellation', async () => {
    const filter = { range: '90m' as const, platforms: [], groupIds: [], models: [] }
    const signal = new AbortController().signal
    await adminV2Source.dimensions(filter, signal)
    await adminV2Source.snapshot(filter, signal)
    await adminV2Source.matrix(filter, 'platform_group', signal)
    await adminV2Source.models(filter, signal)
    await adminV2Source.errors(filter, signal)
    await adminV2Source.users(filter, signal)
    for (const name of ['getDimensions', 'getSnapshot', 'getModels', 'getErrors', 'getUsers'] as const) expect(api[name]).toHaveBeenCalledWith(filter, 'admin-traffic', signal)
    expect(api.getMatrix).toHaveBeenCalledWith(filter, 'platform_group', 'admin-traffic', signal)
  })
})
