import { expect, it } from 'vitest'
import { SearchJobTracker } from './searchJobTracker'

it('replays events that arrive before the call returns, and only those of its own job', () => {
  const jobs = new SearchJobTracker<{ searchId: string }>()
  const first = jobs.begin()
  expect(jobs.stop()).toBeNull() // still in flight: no id to cancel yet
  const second = jobs.begin()
  expect(jobs.accept({ searchId: 'old' })).toBe(false)
  expect(jobs.accept({ searchId: 'new' })).toBe(false)
  expect(jobs.started(first, 'old')).toBeNull() // superseded: the caller cancels it
  expect(jobs.started(second, 'new')).toEqual([{ searchId: 'new' }])
  expect(jobs.accept({ searchId: 'old' })).toBe(false)
  expect(jobs.accept({ searchId: 'new' })).toBe(true)
  expect(jobs.stop()).toBe('new')
  expect(jobs.accept({ searchId: 'new' })).toBe(false)
})
