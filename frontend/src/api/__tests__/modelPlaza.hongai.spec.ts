import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get } = vi.hoisted(() => ({
  get: vi.fn()
}))

vi.mock('@/api/client', () => ({
  apiClient: { get }
}))

import {
  HONGAI_DEEPSEEK_CNY_GROUP_IDS,
  applyHongaiDisplay,
  getModelPlaza,
  type ModelPlazaGroup,
  type ModelPlazaResponse,
  type PlazaModel
} from '@/api/modelPlaza'

function model(name: string): PlazaModel {
  return {
    name,
    platform: 'openai',
    pricing: null,
    official_pricing: { input_price: 1e-6, output_price: 2e-6, cache_write_price: null, cache_read_price: null }
  }
}

function group(id: number, models: PlazaModel[]): ModelPlazaGroup {
  return {
    id,
    name: `group-${id}`,
    description: '',
    platform: 'openai',
    subscription_type: 'standard',
    rate_multiplier: 0.33,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: false,
    models
  }
}

function display(g: ModelPlazaGroup): ModelPlazaGroup {
  const response: ModelPlazaResponse = { description: '', groups: [g] }
  return applyHongaiDisplay(response).groups[0]
}

describe('hongai model plaza RMB display', () => {
  beforeEach(() => {
    get.mockReset()
  })

  it('covers both DeepSeek official-key groups', () => {
    expect([...HONGAI_DEEPSEEK_CNY_GROUP_IDS]).toEqual([68, 72])
  })

  it.each([68, 72])('shows group %i in CNY with DeepSeek RMB list prices', (id) => {
    const [pro, flash, search, fetch] = display(
      group(id, [model('deepseek-v4-pro'), model('deepseek-v4-flash'), model('deepseek-search'), model('DeepSeek-Fetch')])
    ).models

    expect(pro).toMatchObject({ hongai_display_currency: 'CNY', hongai_deepseek_peak: true })
    expect(pro.official_pricing?.input_price).toBeCloseTo(4.5e-6)
    expect(pro.official_pricing?.output_price).toBeCloseTo(13.5e-6)
    expect(pro.official_pricing?.cache_read_price).toBeCloseTo(0.15e-6)

    expect(flash.hongai_deepseek_peak).toBe(true)
    expect(flash.official_pricing?.input_price).toBeCloseTo(1e-6)
    expect(flash.official_pricing?.output_price).toBeCloseTo(4e-6)
    expect(flash.official_pricing?.cache_read_price).toBeCloseTo(0.02e-6)

    for (const tool of [search, fetch]) {
      expect(tool).toMatchObject({
        hongai_display_currency: 'CNY',
        hongai_deepseek_peak: false,
        hongai_official_request_price: '¥0.005/次',
        official_pricing: null
      })
    }
  })

  it('fills RMB catalog prices for groups 22/66/67 and hides listed models', () => {
    const standard = display(group(22, [model('glm-5.1'), model('mimo-v2.5'), model('unknown-model')])).models
    expect(standard.map((m) => m.name)).toEqual(['glm-5.1', 'unknown-model'])
    expect(standard[0].hongai_display_currency).toBe('CNY')
    expect(standard[0].official_pricing?.input_price).toBeCloseTo(6e-6)
    expect(standard[0].official_pricing?.intervals?.map((iv) => iv.tier_label)).toEqual(['输入<32K', '输入≥32K'])
    expect(standard[1]).toMatchObject({ hongai_display_currency: 'CNY', official_pricing: null })

    const group66 = display(group(66, [model('mimo-v2.6-pro'), model('qwen3.7-max')])).models
    expect(group66[0].official_pricing?.input_price).toBeCloseTo(3e-6)
    expect(group66[1].hongai_official_cache_label).toBe('显式 ¥1.20 / 隐式 ¥2.40')
    expect(group66[1].official_pricing?.cache_read_price).toBeNull()

    const group67 = display(group(67, [model('GLM-5.2-1017')])).models
    expect(group67[0].official_pricing?.input_price).toBeCloseTo(8e-6)
  })

  it('leaves other groups untouched', () => {
    const other = group(9, [model('deepseek-v4-pro')])
    expect(display(other)).toBe(other)
  })

  it('applies the display when fetching the plaza', async () => {
    get.mockResolvedValue({ data: { description: '', groups: [group(72, [model('deepseek-v4-pro')])] } })

    const response = await getModelPlaza()

    expect(get).toHaveBeenCalledWith('/model-plaza', { signal: undefined })
    expect(response.groups[0].models[0].hongai_display_currency).toBe('CNY')
  })
})
