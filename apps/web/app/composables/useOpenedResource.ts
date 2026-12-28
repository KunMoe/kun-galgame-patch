// The resource whose page a signed-out reader has open under a game they
// confirmed; useApi asks for that page's comments and files under the same terms.
export const useOpenedResource = () =>
  useState('kun-nsfw-opened-resource', () => 0)
