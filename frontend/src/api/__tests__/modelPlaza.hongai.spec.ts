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

const peakHours: PlazaModel['time_pricing'] = {
  timezone: 'Asia/Shanghai',
  weekdays_only: true,
  periods: [
    { start_time: '09:00', end_time: '12:00', multiplier: 2 },
    { start_time: '14:00', end_time: '18:00', multiplier: 2 }
  ]
}

function peakModel(name: string): PlazaModel {
  return { ...model(name), time_pricing: peakHours }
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
      group(id, [peakModel('deepseek-v4-pro'), peakModel('deepseek-v4-flash'), model('deepseek-search'), model('DeepSeek-Fetch')])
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

  it('recognises newer Pro names and leaves unknown DeepSeek models without an official price', () => {
    const [v41pro, pro1017, flash1017, other] = display(
      group(72, [
        peakModel('deepseek-v4.1-pro'),
        peakModel('deepseek-v4-pro-1017'),
        peakModel('deepseek-v4.1-flash-1017'),
        peakModel('deepseek-v4-vision')
      ])
    ).models

    for (const pro of [v41pro, pro1017]) {
      expect(pro.official_pricing?.input_price).toBeCloseTo(4.5e-6)
      expect(pro.official_pricing?.output_price).toBeCloseTo(13.5e-6)
    }
    expect(flash1017.official_pricing?.input_price).toBeCloseTo(1e-6)
    expect(other).toMatchObject({ hongai_display_currency: 'CNY', official_pricing: null })
  })

  it('only splits off-peak / peak when the model has a surcharge period', () => {
    const discountOnly: PlazaModel = {
      ...model('deepseek-v4-flash'),
      time_pricing: { timezone: 'Asia/Shanghai', periods: [{ start_time: '00:30', end_time: '08:30', multiplier: 0.5 }] }
    }
    const [plain, discounted, peak] = display(
      group(68, [model('deepseek-v4-pro'), discountOnly, peakModel('deepseek-v4.1-flash')])
    ).models

    expect(plain.hongai_deepseek_peak).toBe(false)
    expect(plain.official_pricing?.input_price).toBeCloseTo(4.5e-6)
    expect(discounted.hongai_deepseek_peak).toBe(false)
    expect(peak.hongai_deepseek_peak).toBe(true)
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
