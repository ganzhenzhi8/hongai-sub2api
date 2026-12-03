import type { ProbeDashboard, ProbeMetric, ProbeRow, ProbeError } from './managementApi'

export function probeHealth(metric: ProbeMetric) {
  if (!metric.total) return 'unknown'
  const success = metric.success / metric.total
  if (success < .8) return 'critical'
  if (success < .98 || metric.slow > 0) return 'warning'
  return 'healthy'
}
export function probeSummary(rows: ProbeRow[]) {
  const total = rows.reduce((sum, row) => sum + row.metric.total, 0)
  const success = rows.reduce((sum, row) => sum + row.metric.success, 0)
  const samples = rows.reduce((sum, row) => sum + row.metric.latency_samples, 0)
  const duration = rows.reduce((sum, row) => sum + (row.metric.avg_ms || 0) * row.metric.latency_samples, 0)
  return { total, success, failures: total - success, average: samples ? duration / samples : null }
}
export function probeSlots(data: ProbeDashboard) {
  const step = data.bucket_seconds * 1000
  const end = Date.parse(data.end)
  const starts: string[] = []
  for (let cursor = Math.floor(Date.parse(data.start) / step) * step; cursor < end; cursor += step) starts.push(new Date(cursor).toISOString())
  return starts
}
export function alignProbeRows(rows: ProbeRow[], starts: string[]) {
  return rows.map(row => {
    const buckets = new Map(row.buckets.map(bucket => [new Date(bucket.bucket_start).toISOString(), bucket]))
    return { row, slots: starts.map(start => ({ start, bucket: buckets.get(start) })) }
  })
}

// Prefer real observations per account/model/bucket, including real failures.
// Empty intervals may use a probe, without double-counting the same interval.
export function preferTrafficRows(data: ProbeDashboard): ProbeRow[] {
  const probes = new Map(data.items.map(row => [`${row.id}:${row.model}`, row]))
  const real = new Map((data.local_items || []).map(row => [`${row.id}:${row.model}`, row]))
  return [...new Set([...probes.keys(), ...real.keys()])].map(key => {
    const p = probes.get(key), r = real.get(key)
    if (!r) return { ...p!, data_source: 'probe', buckets: p!.buckets.map(b => ({...b, data_source:'probe'})) }
    const buckets = new Map((p?.buckets || []).filter(b=>b.total>0).map(b=>[new Date(b.bucket_start).toISOString(), {...b,data_source:'probe'}]))
    for (const b of r.buckets) if (b.total>0) buckets.set(new Date(b.bucket_start).toISOString(), {...b,data_source:'real_usage'})
    const values = [...buckets.values()].sort((a,b)=>Date.parse(a.bucket_start)-Date.parse(b.bucket_start))
    if (!values.length) return {...(r.metric.total?r:p||r), buckets:values}
    const summary = probeSummary(values.map(b=>({...r,metric:b})))
    const sources=new Set(values.map(b=>b.data_source))
    const metric: ProbeMetric = sources.size===1 ? (sources.has('real_usage')?r.metric:p!.metric) : {
      total:summary.total,success:summary.success,slow:values.reduce((n,b)=>n+b.slow,0),
      latency_samples:values.reduce((n,b)=>n+b.latency_samples,0),avg_ms:summary.average,
      p50_ms:null,p90_ms:null,first_token_avg_ms:null,first_token_p50_ms:null,
      first_token_p90_ms:null,tokens_per_second:null,cache_rate:null,
    }
    return {...r,data_source:sources.size===1?[...sources][0]:'mixed',metric,buckets:values}
  })
}

export function preferTrafficErrors(data: ProbeDashboard, row: ProbeRow): ProbeError[] {
  const selected=new Map(row.buckets.map(b=>[new Date(b.bucket_start).toISOString(),b.data_source]))
  const eligible=(errors: ProbeError[],source:string) => errors.filter(e=>e.monitor_id===row.id && e.model===row.model && (e.bucket_start ? selected.get(new Date(e.bucket_start).toISOString())===source : row.data_source===source))
  const errors=[...eligible(data.local_errors||[],'real_usage'),...eligible(data.errors,'probe')]
  const result=new Map<string,ProbeError>()
  for(const e of errors){const key=`${e.status}:${e.message}`;const prior=result.get(key);result.set(key,{...e,count:(prior?.count||0)+e.count})}
  return [...result.values()].sort((a,b)=>b.count-a.count)
}
