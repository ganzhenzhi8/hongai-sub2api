import { describe, it, expect } from 'vitest'
import { alignProbeRows, probeHealth, probeSlots, probeSummary, preferTrafficRows, preferTrafficErrors } from '../probeDashboard'
import type { ProbeMetric, ProbeRow, ProbeDashboard } from '../managementApi'
const metric: ProbeMetric = {total:10,success:10,slow:0,latency_samples:10,p50_ms:1000,p90_ms:2000,avg_ms:1000}
const row: ProbeRow = {id:1,name:'one',provider:'openai',model:'m',enabled:true,metric,buckets:[]}
describe('probe dashboard real data',()=>{
 it('prefers real failures over healthy probes and fills only missing buckets',()=>{
  const a='2026-10-22T12:00:00Z', b='2026-10-22T12:03:00Z'
  const good={...metric,total:1,success:1,latency_samples:1}
  const bad={...metric,total:2,success:0,latency_samples:0,avg_ms:null}
  const data={start:a,end:'2026-10-22T12:06:00Z',bucket_seconds:180,items:[{...row,metric:{...good,total:2,success:2},buckets:[{...good,bucket_start:a},{...good,bucket_start:b}]}],local_items:[{...row,account_id:7,metric:bad,buckets:[{...bad,bucket_start:a}]}],errors:[],local_errors:[{monitor_id:1,model:'m',status:'error',message:'real failure',count:2,bucket_start:a}]} as ProbeDashboard
  const merged=preferTrafficRows(data)[0]
  expect(merged.metric.total).toBe(3);expect(merged.metric.success).toBe(1)
  expect(merged.buckets[0].data_source).toBe('real_usage');expect(merged.buckets[1].data_source).toBe('probe')
  expect(merged.account_id).toBe(7);expect(merged.metric.p50_ms).toBeNull()
  data.errors=[{monitor_id:1,model:'m',status:'error',message:'overlapped probe',count:1,bucket_start:a},{monitor_id:1,model:'m',status:'error',message:'fallback probe',count:1,bucket_start:b}]
  const errors=preferTrafficErrors(data,merged)
  expect(errors.map(e=>e.message)).toEqual(['real failure','fallback probe'])
 })
 it('preserves independent probes and distinct models while keeping empty data unknown',()=>{
  const data={items:[row,{...row,model:'m2',metric:{...metric,total:0,success:0}}],local_items:[],errors:[],local_errors:[]} as unknown as ProbeDashboard
  const rows=preferTrafficRows(data);expect(rows).toHaveLength(2);expect(rows[0].data_source).toBe('probe');expect(probeHealth(rows[1].metric)).toBe('unknown')
 })
 it('keeps empty, slow and failed intervals distinct',()=>{expect(probeHealth({...metric,total:0})).toBe('unknown');expect(probeHealth(metric)).toBe('healthy');expect(probeHealth({...metric,slow:1})).toBe('warning');expect(probeHealth({...metric,success:7})).toBe('critical')})
 it('weights average by successful latency samples, not by account count',()=>{const summary=probeSummary([row,{...row,id:2,metric:{...metric,total:1,success:0,latency_samples:0,avg_ms:null}}]);expect(summary.average).toBe(1000);expect(summary.failures).toBe(1);expect(probeSummary([]).average).toBeNull()})
 it('preserves missing intervals instead of stretching old data',()=>{const data={start:'2026-10-10T00:01:00Z',end:'2026-10-10T00:15:00Z',bucket_seconds:300} as ProbeDashboard;const starts=probeSlots(data);expect(starts).toHaveLength(3);const aligned=alignProbeRows([{...row,buckets:[{...metric,bucket_start:starts[1]}]}],starts);expect(aligned[0].slots[0].bucket).toBeUndefined();expect(aligned[0].slots[1].bucket?.total).toBe(10);expect(aligned[0].slots[2].bucket).toBeUndefined()})
 it('aligns one-minute samples into three-minute display buckets',()=>{const data={start:'2026-10-10T00:01:00Z',end:'2026-10-10T00:10:00Z',bucket_seconds:180} as ProbeDashboard;expect(probeSlots(data)).toEqual(['2026-10-10T00:00:00.000Z','2026-10-10T00:03:00.000Z','2026-10-10T00:06:00.000Z','2026-10-10T00:09:00.000Z'])})
})
