import { describe, expect, it } from 'vitest'
import { agentBrowseLink } from './agentBrowse'

const browse = (over: Partial<AgentBrowse>): AgentBrowse => ({
  target: 'works',
  ids: ['118', '638'],
  names: ['治愈', '温馨'],
  sort: 'popular',
  sorts: ['popular', 'newest'],
  total: 38,
  ...over
})

describe('agentBrowseLink', () => {
  it('opens the library with the tags the agent browsed', () => {
    expect(agentBrowseLink(browse({}))).toEqual({
      key: '118,638:popular',
      label: '去鲲 Galgame 论坛数据按「治愈」「温馨」筛选热门作品',
      href: '/gallib?tag_ids=118%2C638'
    })
    expect(agentBrowseLink(browse({ sort: 'newest' }))?.href).toBe(
      '/gallib?tag_ids=118%2C638&sort_field=release_date'
    )
    expect(agentBrowseLink(browse({ sort: 'classic' }))?.href).toBe(
      '/gallib?tag_ids=118%2C638'
    )
  })

  it('has no page for characters or unusable ids', () => {
    expect(agentBrowseLink(browse({ target: 'characters' }))).toBeNull()
    expect(agentBrowseLink(browse({ ids: ['x', '0'] }))).toBeNull()
  })
})
