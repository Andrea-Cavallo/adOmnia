# Every public definition in std/ (bind, cli and ws included; abi lives in pkg/abi), one line each, qualified by its
# namespace. This is an index for rg, not a reference: find a name with
# rg -i 'WORD' skills/blood/std.sig, then read the definition (its /// docs, its attributes)
# in std/ in this repo. Service and trait ops are qualified with their owner's name.
# priv definitions, std.rt internals and test files are not shown.
# Regenerate after editing std/: blood-dev gen-std-sig > skills/blood/std.sig
struct bind.TooLarge { limit: u64 }
trait cli.Command
fn cli.Command.spec() -> cli.Spec
trait std.Show
fn std.Show.show(x: Self) -> str
trait std.Eq
enum std.Ordering { Less, Equal, Greater }
enum std.Option<T> { None, Some { value: T } }
impl<T: std.Eq> std.Eq for Option<T>
fn std.Option.is_some<T: ?Discard>(o: Option<T>) -> bool
fn std.Option.unwrap_or<T>(move o: Option<T>, move fallback: T) -> T
struct std.Vec<T> { .. }
fn std.Vec.new<T: ?Discard>() -> Vec<T>
fn std.Vec.with_capacity<T>(n: u64) -> Vec<T>
fn std.Vec.push<T>(mut v: Vec<T>, move x: T)
fn std.Vec.len<T: ?Discard>(v: std.Vec<T>) -> u64
fn std.Vec.sort_by<T>(mut v: Vec<T>, cmp: (T, T) -> std.Ordering fails E) fails E
fn std.text.byte(s: str, i: u64) -> u8 = @intrinsic("str_byte")
fn std.text.len(s: str) -> u64 = @intrinsic("str_len")
fn std.text.push(mut s: str, t: str)
fn std.text.trim(s: str) -> view str
fn std.text.join(xs: Vec<str>, sep: str) -> str
struct std.text.Chars { at: u64, .. }
const std.u64.MAX: u64 = 18446744073709551615
fn std.u64.to_u8(x: u64) -> u8 = @intrinsic("cast")
fn std.u64.from_bits(hi: u32, lo: u32) -> u64
fn std.slice.len<T: ?Discard>(xs: [T]) -> u64 = @intrinsic("slice_len")
fn std.slice.new<T>(len: u64, init: T) -> [T] needs { std.mem.Arena } = @intrinsic("region_slice_new")
fn std.bytes.find_byte(bytes: [u8], from: u64, to: u64, b: u8) -> u64
enum std.sys.IoKind { NotFound, Other { code: i32 } }
struct std.sys.IoError { kind: std.sys.IoKind, path: str }
fn std.sys.IoError.message(e: std.sys.IoError) -> str
shareable service std.sys.Stdio default std.sys.Stdio.Live
fn std.sys.Stdio.eprintln(s: str)
fn std.sys.Stdio.write_out(bytes: [u8]) fails { std.sys.IoError }
layer std.sys.Stdio.Live: std.sys.Stdio
bundle std.sys.Host = { std.sys.Stdio.Live }
fn std.test.temp_name() -> str
mystery std.future.Thing (with no known form
fn std.broken(a: u64
