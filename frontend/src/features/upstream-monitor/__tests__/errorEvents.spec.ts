import { describe, expect, it } from 'vitest'
import { errorEntities } from '../errorEvents'
import { inDisplayOrder } from '../managementApi'
const event = { group_id: 1, group_name: 'g', account_id: 2, account_name: 'a', model: 'm', category: 'timeout', status_code: 502, upstream_status_code: 0, message: 'timeout', count: 3 }
describe('monitor ordering and error breakdown', () => {
  it('orders saved groups without dropping newly created ones', () => { expect(inDisplayOrder([{id:1},{id:2},{id:3}], [2,1], row=>row.id).map(row=>row.id)).toEqual([2,1,3]) })
  it('sums counts per group and retains account reasons', () => { const rows=errorEntities([event,{...event,account_id:4,count:2}], 'group'); expect(rows).toHaveLength(1); expect(rows[0].count).toBe(5); expect(rows[0].details).toHaveLength(2) })
  it('separates accounts and labels unassigned errors', () => { const rows=errorEntities([event,{...event,account_id:0,account_name:'',count:7}], 'account'); expect(rows[0].name).toBe('未关联'); expect(rows[0].count).toBe(7); expect(rows[1].id).toBe(2) })
})
