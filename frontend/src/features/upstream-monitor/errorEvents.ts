import type { ErrorEvent } from './managementApi'
export function errorEntities(events: ErrorEvent[], dimension: 'group' | 'account') {
  const rows = new Map<number, { id: number; name: string; count: number; details: ErrorEvent[] }>()
  for (const event of events) {
    const id = dimension === 'group' ? event.group_id : event.account_id
    const name = (dimension === 'group' ? event.group_name : event.account_name) || (id ? `#${id}` : '未关联')
    if (!rows.has(id)) rows.set(id, { id, name, count: 0, details: [] })
    const row = rows.get(id)!; row.count += event.count; row.details.push(event)
  }
  return [...rows.values()].sort((a, b) => b.count - a.count)
}
