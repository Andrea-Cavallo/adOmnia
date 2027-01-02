/** Casi salvati per funzione: solo in locale, con i valori in chiaro. */
import { isLocalPath, isRecord } from './fakeRunParse'
import type { FakeRunCase, FakeRunInput, HttpInput } from './fakeRunTypes'
import { readStoredList, writeStoredList } from './storedList'

export const FAKE_RUN_CASES_KEY = 'adomnia.codestudio.fakeRunCases'
const MAX_CASES = 200

type Entry = [functionKey: string, value: FakeRunCase]

const hasText = (value: Record<string, unknown>, ...keys: string[]): boolean => keys.every((key) => typeof value[key] === 'string')

const isInput = (item: unknown): item is FakeRunInput => isRecord(item) && hasText(item, 'name', 'type', 'value')

function isHttp(item: unknown): item is HttpInput {
  return isRecord(item) && hasText(item, 'method', 'path', 'body') && isLocalPath(item.path as string)
    && isRecord(item.headers) && Object.values(item.headers).every((value) => typeof value === 'string')
}

function isCase(item: unknown): item is FakeRunCase {
  return isRecord(item) && hasText(item, 'id', 'name', 'description')
    && (item.inputs === null || (Array.isArray(item.inputs) && item.inputs.every((input) => isInput(input))))
    && (item.http === null || isHttp(item.http))
}

const isEntry = (item: unknown): item is Entry => Array.isArray(item) && typeof item[0] === 'string' && isCase(item[1])

const load = (): Entry[] => readStoredList(FAKE_RUN_CASES_KEY, isEntry)

const without = (functionKey: string, id: string): Entry[] => load().filter(([key, value]) => key !== functionKey || value.id !== id)

/** Dal più vecchio al più nuovo. */
export function readCases(functionKey: string): FakeRunCase[] {
  return load().filter(([key]) => key === functionKey).map(([, value]) => value)
}

export function saveCase(functionKey: string, value: FakeRunCase): void {
  writeStoredList<Entry>(FAKE_RUN_CASES_KEY, [...without(functionKey, value.id), [functionKey, value]], MAX_CASES)
}

export function removeCase(functionKey: string, id: string): void {
  writeStoredList(FAKE_RUN_CASES_KEY, without(functionKey, id), MAX_CASES)
}
