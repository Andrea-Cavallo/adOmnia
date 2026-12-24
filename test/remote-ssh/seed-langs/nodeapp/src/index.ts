// Fixture project for the Remote SSH language tests (P6).
export function greet(who: string): string {
  return `hello ${who}`
}

if (process.argv[1]?.endsWith('index.ts')) console.log(greet('remote'))
