const MISSING = [40000, 40400]
const RATE_LIMITED = 42900

// The HTTP status of a page whose main read failed, by the code it failed with.
// Every one of these used to be a 200: search engines kept addresses that were
// gone, and would have dropped the ones an outage had only made unreadable.
export const pageStatusFor = (code: number) => {
  if (code === 0 || code === WORK_HIDDEN_CODE) return 200
  if (code === WORK_DELETED_CODE) return 410
  if (MISSING.includes(code)) return 404
  return code === RATE_LIMITED ? 429 : 503
}

export const usePageStatus = (code: number | undefined) => {
  const event = useRequestEvent()
  const status = pageStatusFor(code ?? -1)
  if (event && status !== 200) setResponseStatus(event, status)
}
