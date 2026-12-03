export function reportStepGroups(entries, units = []) {
 const groups = []
 for (const entry of entries) {
  const {step, index} = entry
  const previous = groups.at(-1)
  const unit = units.findIndex(item => item.start <= index && index < item.end)
  const canGroup = ['success', 'skipped'].includes(step.status)
  if (canGroup && previous && previous.end === index - 1 &&
      previous.status === step.status && previous.unit === unit &&
      previous.service === step.service && previous.skipReason === step.skip_reason) {
   previous.end = index
   previous.entries.push(entry)
  } else {
   groups.push({start:index, end:index, status:step.status, service:step.service, skipReason:step.skip_reason, unit, entries:[entry]})
  }
 }
 return groups
}
