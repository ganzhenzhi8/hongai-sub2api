import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../client'
import { getMatrix, getConfig, updateConfig, repeatedArrayParamsSerializer, type MonitorConfig } from '../channelMonitorV2'

afterEach(() => vi.restoreAllMocks())

describe('channel monitor V2 query serialization', () => {
  it('keeps site and private configuration endpoints separate', async () => {
    const get=vi.spyOn(apiClient,'get').mockResolvedValue({data:{version:1}})
    const put=vi.spyOn(apiClient,'put').mockResolvedValue({data:{version:2}})
    const value={version:1} as MonitorConfig
    await getConfig();expect(get).toHaveBeenLastCalledWith('/admin/channel-monitor-v2/config')
    await getConfig('admin-traffic');expect(get).toHaveBeenLastCalledWith('/admin/traffic-monitor-v2/config')
    await updateConfig(value);expect(put).toHaveBeenLastCalledWith('/admin/channel-monitor-v2/config',value)
    await updateConfig(value,'admin-traffic');expect(put).toHaveBeenLastCalledWith('/admin/traffic-monitor-v2/config',value)
  })
  it('uses repeated keys without bracket suffixes for array filters', () => {
    const query = repeatedArrayParamsSerializer({
      range: '90m',
      platform: ['openai', 'grok'],
      group_id: [1, 2],
      model: undefined,
      group_by: 'platform_group_model',
    })

    expect(query).toBe('range=90m&platform=openai&platform=grok&group_id=1&group_id=2&group_by=platform_group_model')
    expect(query).not.toContain('%5B%5D')
  })

  it('sends the matrix grouping with the shared filters', async () => {
    const get = vi.spyOn(apiClient, 'get').mockResolvedValue({
      data: { coverage: {}, group_by: 'platform_group', items: [] },
    })

    await getMatrix({ range: '24h', platforms: ['openai'], groupIds: [7], models: [] }, 'platform_group', true)

    expect(get).toHaveBeenCalledWith('/admin/channel-monitor-v2/matrix', expect.objectContaining({
      params: {
        range: '24h',
        platform: ['openai'],
        group_id: [7],
        model: undefined,
        group_by: 'platform_group',
      },
    }))
  })
})
