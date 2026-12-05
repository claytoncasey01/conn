export function refreshBusy(r: { seq: number; done: number } | undefined, waitingFor: number | null, staleOk = false): boolean {
  if (!r) return false
  if (r.seq > r.done) return true
  if (waitingFor === null) return false
  if (waitingFor > r.seq) return staleOk
  return r.done < waitingFor
}
