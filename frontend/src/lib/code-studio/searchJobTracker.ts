/**
 * Decides which streamed search events belong to the search on screen. Events can arrive before the
 * call that started the job returns (always possible, likely on a slow remote connection): they are
 * held until the id is known, so a superseded job is never mistaken for the current one.
 */
export class SearchJobTracker<E extends { searchId?: string }> {
  private generation = 0
  private current: string | null = null
  private early: E[] | null = null

  /** A new search is about to start; pass the returned token to `started`. */
  begin(): number {
    this.generation += 1
    this.current = null
    this.early = []
    return this.generation
  }

  /** The job has its id: returns its early events, or null when it was superseded and must be cancelled. */
  started(token: number, id: string): E[] | null {
    if (token !== this.generation || !this.early) return null
    const own = this.early.filter((event) => event.searchId === id)
    this.current = id
    this.early = null
    return own
  }

  /** True when the event belongs to the running search. */
  accept(event: E): boolean {
    if (this.current !== null) return event.searchId === this.current
    this.early?.push(event)
    return false
  }

  isCurrent(token: number): boolean {
    return token === this.generation
  }

  /** Forgets the running search and returns its id, if it needs cancelling. */
  stop(): string | null {
    const id = this.current
    this.generation += 1
    this.current = null
    this.early = null
    return id
  }
}
