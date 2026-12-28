// For definePageMeta: an address that names no record is a 404 before anything
// is asked of the API. /resource/$id, sent once a minute by somebody's broken
// script, was answered 200 after three requests for the resource NaN.
export const isRecordRoute = (route: { params: Record<string, unknown> }) =>
  /^[1-9]\d{0,9}$/.test(String(route.params.id))
