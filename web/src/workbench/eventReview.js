import {formatUnixTime} from '../shared/datePresentation.js'

export function receiptKey(e) {
  return JSON.stringify([e.actor,e.digest || e.operation_id])
}

export function reviewState(e) {
  if (e.promoted_change_id) return 'promoted'
  if (e.ignored_by) return 'ignored'
  if (e.status === 'success') return 'pending'
  return e.status === 'failed' ? 'failed' : 'uncertain'
}

export function receiptSummary(events) {
  const promoted = new Set()
  const counts = {pending:0,uncertain:0,ignored:0,failed:0,promoted:0}
  for (const event of events) {
    counts[reviewState(event)]++
    if (event.promoted_change_id) promoted.add(event.promoted_change_id)
  }
  return {...counts, items:promoted.size, merged:counts.promoted-promoted.size}
}

export function sessionGroups(events,suggestions={}) {
  const groups = new Map()
  for (const e of events) {
    const date=formatUnixTime(e.started_at).split(' ')[0]
    const key=JSON.stringify([e.actor,e.session_ref || [e.service,date]])
    if (!groups.has(key)) groups.set(key,{
      key, actor:e.actor, session:e.session_ref, name:e.session_ref?'会话 '+e.session_ref.slice(-8):e.service+' · '+date,
      hint:e.session_ref && Object.hasOwn(suggestions,e.session_ref) ? suggestions[e.session_ref] : null,
      start:e.started_at,end:e.started_at,events:[],rows:[]
    })
    const group=groups.get(key)
    group.start=Math.min(group.start,e.started_at)
    group.end=Math.max(group.end,e.started_at)
    group.events.push(e)
    const state=reviewState(e)
    const previous=state==='pending'||state==='promoted' ? group.rows.find(row=>
      row.state===state && receiptKey(row.event)===receiptKey(e)) : null
    if (previous) previous.events.push(e)
    else group.rows.push({event:e,state,events:[e]})
  }
  return [...groups.values()].map(group=>({...group,services:[...new Set(group.events.map(e=>e.service))]}))
}

export function deliverySelection(events,selected,separate) {
  const ids=new Set(selected), independent=new Set(separate)
  const counts=new Map(), items=new Set()
  for (const event of events) {
    if (!['pending','promoted'].includes(reviewState(event)) || event.separate_delivery) continue
    const key=receiptKey(event)
    counts.set(key,(counts.get(key)||0)+1)
  }
  const chosen=events.filter(event=>ids.has(event.operation_id) && reviewState(event)==='pending')
  for (const e of chosen) items.add(independent.has(e.operation_id) ? e.operation_id : receiptKey(e))
  return {count:items.size, repeated:chosen.filter(e=>counts.get(receiptKey(e))>1), chosen}
}

export function addToSelection(current,scope,added) {
  return [...new Set([...(current ?? scope.map(c=>c.id)),...added])]
}
