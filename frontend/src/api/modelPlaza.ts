/**
 * Model Plaza API（公开端点，可匿名访问）
 * 以分组为中心的模型价目：分组信息 + 模型渠道定价 + LiteLLM 官方参考价。
 * 带 token 请求时后端会额外返回专属分组与用户专属倍率。
 */

import { apiClient } from './client'
import type { UserPricingInterval, UserSupportedModelPricing } from './channels'
import hongaiOfficialCnyPricing from './hongaiOfficialCnyPricing.json'

/** 官方参考价（USD per token，与计费目录同源；字段缺失 = 目录未覆盖）。 */
export interface PlazaOfficialPricing {
  input_price: number | null
  output_price: number | null
  /** 5m 缓存写入（= LiteLLM cache_creation）。 */
  cache_write_price: number | null
  /** 1h 缓存写入（LiteLLM cache_creation_above_1hr），多数模型缺失。 */
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price: number | null
  /** 官方长上下文阶梯（多档模型才有），不受分组开关影响。 */
  intervals?: UserPricingInterval[]
}

/**
 * 多档时的计价基准：
 * - whole_request：整单按所在档单价计价（目录阶梯、渠道区间）；
 * - marginal：仅超出阈值的部分按该档单价计价（平台旧规则）。
 */
export type PlazaLongContextBasis = 'whole_request' | 'marginal'

/** 分时倍率时段：配置时区当天 [start_time, end_time) 内整单实付乘 multiplier。 */
export interface PlazaTimePricingPeriod {
  start_time: string
  end_time: string
  multiplier: number
  /** hongai：同倍率的多个时段合并成一行展示时，列出全部时段。 */
  windows?: PlazaTimePricingPeriod[]
}

/** 计费会生效的分时倍率（仅倍率 ≠ 1 的时段，已按开始时间升序）。 */
export interface PlazaTimePricing {
  /** IANA 时区名，如 Asia/Shanghai。 */
  timezone: string
  /** true 时时段仅周一至周五生效，周末整天按标准价计费。 */
  weekdays_only?: boolean
  periods: PlazaTimePricingPeriod[]
}

export interface PlazaModel {
  name: string
  platform: string
  /** 实收口径的展示定价：档位可提供绝对单价或相对基础价倍率；均为标准时段价。 */
  pricing: UserSupportedModelPricing | null
  official_pricing: PlazaOfficialPricing | null
  /** 仅多档模型返回。 */
  long_context_basis?: PlazaLongContextBasis
  /** 仅配置了分时倍率的模型返回。 */
  time_pricing?: PlazaTimePricing
  /** 以下字段由前端按 hongai 分组补充，后端不返回。 */
  /** 'CNY'：价格按人民币（¥）展示（hongai 站内 1 元 = 1 美元额度）。 */
  hongai_display_currency?: 'CNY'
  /** DeepSeek 峰谷价：模型配了倍率 > 1 的时段时为 true，基础行标「低谷」、加价时段行标「高峰」并按官方高峰价展示。 */
  hongai_deepseek_peak?: boolean
  /** 按次计费工具的官方价文案（如 deepseek-search）。 */
  hongai_official_request_price?: string
  /** 官方缓存价是文字说明（如「显式 / 隐式」两档）时直接展示。 */
  hongai_official_cache_label?: string
}

export interface ModelPlazaGroup {
  id: number
  name: string
  description: string
  platform: string
  /** 'standard' | 'subscription' */
  subscription_type: string
  rate_multiplier: number
  /** 登录且管理员为该用户配了专属倍率时返回；生效倍率 = user_rate ?? rate_multiplier。 */
  user_rate_multiplier?: number
  peak_rate_enabled: boolean
  peak_start: string
  peak_end: string
  peak_rate_multiplier: number
  is_exclusive: boolean
  /** 生图独立倍率：true 时图片计费模型的实付倍率取 image_rate_multiplier，不取分组/专属倍率。 */
  image_rate_independent: boolean
  image_rate_multiplier: number
  /** 视频独立倍率开启时，覆盖视频模型的分组/用户专属倍率。 */
  video_rate_independent: boolean
  video_rate_multiplier: number
  /** 分组是否启用长上下文阶梯计费；false 时实付列只展示最低档，官方阶梯仅供参考。 */
  long_context_pricing_enabled: boolean
  models: PlazaModel[]
}

export interface ModelPlazaResponse {
  /** 管理员配置的全局价格说明（Markdown）。 */
  description: string
  groups: ModelPlazaGroup[]
}

/** hongai 人民币官方价目的一行（元 / 百万 token）；read 为字符串时是缓存价文字说明。 */
interface HongaiCnyCatalogRow {
  label: string
  input: number | null
  output: number | null
  read: number | string | null
  write?: number | null
  write1h?: number | null
}

type HongaiCnyCatalog = Record<string, { rows: HongaiCnyCatalogRow[] } | undefined>

/**
 * DeepSeek 官方 key 渠道（渠道 9）上的分组：68「伪官key」、72「DeepSeek 真官key」。
 * 按 DeepSeek 人民币官方价展示，分时时段行按高峰处理。新增同类分组时加到这里。
 */
export const HONGAI_DEEPSEEK_CNY_GROUP_IDS: readonly number[] = [68, 72]

/** DeepSeek 官方人民币价（元 / 百万 token）。Pro / Flash 以外的模型不展示官方价。 */
const HONGAI_DEEPSEEK_OFFICIAL_CNY = {
  pro: { input: 4.5, output: 13.5, read: 0.15 },
  flash: { input: 1, output: 4, read: 0.02 }
} as const

/** DeepSeek 官方高峰价相对低谷价的倍数；与站内计费的时段倍率无关。 */
export const HONGAI_DEEPSEEK_OFFICIAL_PEAK_MULTIPLIER = 2

/** 按模型名认 DeepSeek 型号：deepseek-v4-pro、deepseek-v4.1-pro-1017 都算 Pro。 */
function deepseekOfficialTier(name: string): keyof typeof HONGAI_DEEPSEEK_OFFICIAL_CNY | null {
  if (/-pro(?:-|$)/.test(name)) return 'pro'
  if (/flash/.test(name)) return 'flash'
  return null
}

/** 按人民币目录（hongaiOfficialCnyPricing.json）补官方价的分组。 */
export const HONGAI_CATALOG_CNY_GROUP_IDS: readonly number[] = [22, 66, 67]

/** 这些模型在人民币目录分组里不展示。 */
const HONGAI_HIDDEN_MODELS = new Set([
  'deepseek-v4-falsh-0731',
  'deepseek-flash-vision-exp',
  'mimo-v2.5',
  'mimo-v2.5-pro',
  'kimi-k2.7',
  'hy4std',
  'hy4-preview-f'
])

const HONGAI_STANDARD_CATALOG: HongaiCnyCatalog = hongaiOfficialCnyPricing.standard
const HONGAI_GROUP66_CATALOG: HongaiCnyCatalog = hongaiOfficialCnyPricing.group66

const perMillion = (value: unknown): number | null => (typeof value === 'number' ? value / 1_000_000 : null)

function toOfficialPricing(row: Partial<HongaiCnyCatalogRow>): PlazaOfficialPricing {
  return {
    input_price: perMillion(row.input),
    output_price: perMillion(row.output),
    cache_read_price: perMillion(row.read),
    cache_write_price: perMillion(row.write),
    cache_write_1h_price: perMillion(row.write1h)
  }
}

/**
 * hongai 是 1 元 = 1 美元额度的站：下列分组的价格按 ¥ 展示，官方参考价换成人民币官方价。
 * - HONGAI_DEEPSEEK_CNY_GROUP_IDS：官方价为 DeepSeek 人民币价，分时时段行按高峰处理；
 * - HONGAI_CATALOG_CNY_GROUP_IDS：按人民币目录补官方价。
 */
function applyHongaiGroupDisplay(group: ModelPlazaGroup): ModelPlazaGroup {
  if (HONGAI_DEEPSEEK_CNY_GROUP_IDS.includes(group.id)) {
    return {
      ...group,
      models: group.models.map((model) => {
        const name = model.name.toLowerCase()
        const isTool = name === 'deepseek-search' || name === 'deepseek-fetch'
        const tier = isTool ? null : deepseekOfficialTier(name)
        // 只有配了加价时段（倍率 > 1）的模型才分「低谷 / 高峰」两行展示。
        const hasPeak = !isTool && (model.time_pricing?.periods ?? []).some((p) => p.multiplier > 1)
        return {
          ...model,
          hongai_display_currency: 'CNY',
          hongai_deepseek_peak: hasPeak,
          hongai_official_request_price: isTool ? '¥0.005/次' : undefined,
          official_pricing: tier ? toOfficialPricing(HONGAI_DEEPSEEK_OFFICIAL_CNY[tier]) : null
        }
      })
    }
  }
  if (!HONGAI_CATALOG_CNY_GROUP_IDS.includes(group.id)) return group
  return {
    ...group,
    models: group.models
      .filter((model) => !HONGAI_HIDDEN_MODELS.has(model.name))
      .map((model) => {
        const key = group.id === 67 ? model.name.toLowerCase().replace(/-1017$/, '') : model.name
        const rows =
          (group.id === 66
            ? HONGAI_GROUP66_CATALOG[key] ?? HONGAI_STANDARD_CATALOG[key]
            : HONGAI_STANDARD_CATALOG[key]
          )?.rows ?? []
        return {
          ...model,
          hongai_display_currency: 'CNY',
          hongai_official_cache_label: typeof rows[0]?.read === 'string' ? rows[0].read : undefined,
          official_pricing: rows.length
            ? {
                ...toOfficialPricing(rows[0]),
                intervals: rows.map((row) => ({
                  ...toOfficialPricing(row),
                  min_tokens: 0,
                  max_tokens: null,
                  tier_label: row.label,
                  per_request_price: null
                }))
              }
            : null
        }
      })
  }
}

export function applyHongaiDisplay(response: ModelPlazaResponse): ModelPlazaResponse {
  return { ...response, groups: response.groups.map(applyHongaiGroupDisplay) }
}

/** 获取模型广场数据。开关未启用时后端返回 404。 */
export async function getModelPlaza(options?: { signal?: AbortSignal }): Promise<ModelPlazaResponse> {
  const { data } = await apiClient.get<ModelPlazaResponse>('/model-plaza', {
    signal: options?.signal
  })
  return applyHongaiDisplay(data)
}

export const modelPlazaAPI = { getModelPlaza }

export default modelPlazaAPI
