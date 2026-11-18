export const useAgentPreview = () => {
  const state = useState('moyu-agent-preview', () => ({
    isOpen: false,
    card: null as AgentEntityCard | null
  }))

  const open = (card: AgentEntityCard) => {
    state.value = { isOpen: true, card }
  }

  const close = () => {
    state.value.isOpen = false
  }

  return { state, open, close }
}
