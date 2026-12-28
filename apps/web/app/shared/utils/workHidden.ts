// What the API answers, HTTP 404, for a work that exists and that the reader's
// content setting hides.
export const WORK_HIDDEN_CODE = 40410

export interface HiddenWork {
  galgame_id: number
}
