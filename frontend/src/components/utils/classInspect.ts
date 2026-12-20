interface ClassMember {
  flags: number
  name: string
  descriptor: string
  code?: Uint8Array
}

interface ClassStructure {
  version: { major: number; minor: number }
  cpCount: number
  accessFlags: number
  thisClass: string
  superClass: string
  interfaces: string[]
  fields: ClassMember[]
  methods: ClassMember[]
  cp: CpEntry[]
  bootstrapMethods: number[][]
}

type CpEntry = {
  tag: number
  value?: string | number | bigint
  nameIndex?: number
  classIndex?: number
  nameAndTypeIndex?: number
  descriptorIndex?: number
  referenceKind?: number
  referenceIndex?: number
  bootstrapMethodAttrIndex?: number
} | null

function javaVersionName(major: number): string {
  const map: Record<number, string> = {
    45: ' (Java 1.1)', 46: ' (Java 1.2)', 47: ' (Java 1.3)', 48: ' (Java 1.4)',
    49: ' (Java 5)', 50: ' (Java 6)', 51: ' (Java 7)', 52: ' (Java 8)',
    53: ' (Java 9)', 54: ' (Java 10)', 55: ' (Java 11)', 56: ' (Java 12)',
    57: ' (Java 13)', 58: ' (Java 14)', 59: ' (Java 15)', 60: ' (Java 16)',
    61: ' (Java 17)', 62: ' (Java 18)', 63: ' (Java 19)', 64: ' (Java 20)',
    65: ' (Java 21)', 66: ' (Java 22)', 67: ' (Java 23)',
  }
  return map[major] ?? ''
}

function jvmTypeToJava(desc: string, pos = 0): { type: string; end: number } {
  const c = desc[pos]
  switch (c) {
    case 'B': return { type: 'byte', end: pos + 1 }
    case 'C': return { type: 'char', end: pos + 1 }
    case 'D': return { type: 'double', end: pos + 1 }
    case 'F': return { type: 'float', end: pos + 1 }
    case 'I': return { type: 'int', end: pos + 1 }
    case 'J': return { type: 'long', end: pos + 1 }
    case 'S': return { type: 'short', end: pos + 1 }
    case 'Z': return { type: 'boolean', end: pos + 1 }
    case 'V': return { type: 'void', end: pos + 1 }
    case 'L': {
      const end = desc.indexOf(';', pos)
      if (end === -1) return { type: '?', end: desc.length }
      const raw = desc.slice(pos + 1, end).replace(/\//g, '.')
      const simple = raw.startsWith('java.lang.') ? raw.slice(10) : raw
      return { type: simple, end: end + 1 }
    }
    case '[': {
      const inner = jvmTypeToJava(desc, pos + 1)
      return { type: inner.type + '[]', end: inner.end }
    }
    default: return { type: '?', end: pos + 1 }
  }
}

function parseMethodDescriptor(desc: string): { params: string[]; returnType: string } {
  if (!desc.startsWith('(')) return { params: [], returnType: '?' }
  const closeIdx = desc.indexOf(')')
  if (closeIdx === -1) return { params: [], returnType: '?' }
  const paramStr = desc.slice(1, closeIdx)
  const params: string[] = []
  let pos = 0
  while (pos < paramStr.length) {
    const { type, end } = jvmTypeToJava(paramStr, pos)
    params.push(type)
    if (end <= pos) break
    pos = end
  }
  const { type: returnType } = jvmTypeToJava(desc.slice(closeIdx + 1))
  return { params, returnType }
}

function decodeClassModifiers(flags: number): string {
  const mods: string[] = []
  if (flags & 0x0001) mods.push('public')
  if (flags & 0x4000) { mods.push('enum'); return mods.join(' ') }
  if (flags & 0x2000) { mods.push('@interface'); return mods.join(' ') }
  if (flags & 0x0200) {
    if (flags & 0x0400) mods.push('abstract')
    mods.push('interface')
    return mods.join(' ')
  }
  if (flags & 0x0400) mods.push('abstract')
  else if (flags & 0x0010) mods.push('final')
  mods.push('class')
  return mods.join(' ')
}

function decodeMemberModifiers(flags: number, isMethod = false): string {
  const mods: string[] = []
  if (flags & 0x0001) mods.push('public')
  else if (flags & 0x0002) mods.push('private')
  else if (flags & 0x0004) mods.push('protected')
  if (flags & 0x0008) mods.push('static')
  if (flags & 0x0010) mods.push('final')
  if (isMethod) {
    if (flags & 0x0020) mods.push('synchronized')
    if (flags & 0x0100) mods.push('native')
    if (flags & 0x0400) mods.push('abstract')
  } else {
    if (flags & 0x0020) mods.push('volatile')
    if (flags & 0x0040) mods.push('transient')
  }
  return mods.join(' ')
}

function cpUtf8(cp: CpEntry[], index: number): string {
  const e = cp[index]
  return e?.tag === 1 ? String(e.value) : `#${index}`
}

function cpClassName(cp: CpEntry[], index: number): string {
  const e = cp[index]
  if (!e || e.tag !== 7 || !e.nameIndex) return `#${index}`
  return cpUtf8(cp, e.nameIndex).replace(/\//g, '.')
}

function cpNameAndType(cp: CpEntry[], index: number): { name: string; descriptor: string } {
  const entry = cp[index]
  if (!entry || entry.tag !== 12) return { name: `#${index}`, descriptor: '' }
  return {
    name: cpUtf8(cp, entry.nameIndex ?? 0),
    descriptor: cpUtf8(cp, entry.descriptorIndex ?? 0),
  }
}

function cpMember(cp: CpEntry[], index: number): { owner: string; name: string; descriptor: string } {
  const entry = cp[index]
  if (!entry) return { owner: '', name: `#${index}`, descriptor: '' }
  const member = cpNameAndType(cp, entry.nameAndTypeIndex ?? 0)
  return { owner: cpClassName(cp, entry.classIndex ?? 0), ...member }
}

function quoteJava(value: string): string {
  // JSON.stringify already writes control characters in their escaped form.
  return JSON.stringify(value)
}

function cpValue(cp: CpEntry[], index: number): string {
  const entry = cp[index]
  if (!entry) return `#${index}`
  if (entry.tag === 8) return quoteJava(cpUtf8(cp, entry.nameIndex ?? 0))
  if (entry.tag === 3 || entry.tag === 4) return String(entry.value)
  if (entry.tag === 5) return `${String(entry.value)}L`
  if (entry.tag === 6) return `${String(entry.value)}d`
  return `#${index}`
}

function parseClassStructure(bytes: Uint8Array): ClassStructure | string {
  try {
    const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
    let offset = 8
    const cpCount = view.getUint16(offset); offset += 2
    const cp: CpEntry[] = [null]
    for (let i = 1; i < cpCount; i++) {
      const tag = view.getUint8(offset); offset += 1
      switch (tag) {
        case 1: {
          const len = view.getUint16(offset); offset += 2
          const value = new TextDecoder().decode(bytes.slice(offset, offset + len))
          offset += len; cp[i] = { tag, value }; break
        }
        case 3: cp[i] = { tag, value: view.getInt32(offset) }; offset += 4; break
        case 4: cp[i] = { tag, value: view.getFloat32(offset) }; offset += 4; break
        case 5: cp[i] = { tag, value: view.getBigInt64(offset) }; offset += 8; i++; cp[i] = null; break
        case 6: cp[i] = { tag, value: view.getFloat64(offset) }; offset += 8; i++; cp[i] = null; break
        case 7: case 8: case 19: case 20:
          cp[i] = { tag, nameIndex: view.getUint16(offset) }; offset += 2; break
        case 9: case 10: case 11:
          cp[i] = { tag, classIndex: view.getUint16(offset), nameAndTypeIndex: view.getUint16(offset + 2) }; offset += 4; break
        case 12:
          cp[i] = { tag, nameIndex: view.getUint16(offset), descriptorIndex: view.getUint16(offset + 2) }; offset += 4; break
        case 15:
          cp[i] = { tag, referenceKind: view.getUint8(offset), referenceIndex: view.getUint16(offset + 1) }; offset += 3; break
        case 16:
          cp[i] = { tag, descriptorIndex: view.getUint16(offset) }; offset += 2; break
        case 17: case 18:
          cp[i] = { tag, bootstrapMethodAttrIndex: view.getUint16(offset), nameAndTypeIndex: view.getUint16(offset + 2) }; offset += 4; break
        default: return `Constant pool: unsupported tag ${tag} at entry ${i}`
      }
    }
    const accessFlags = view.getUint16(offset); offset += 2
    const thisClassIdx = view.getUint16(offset); offset += 2
    const superClassIdx = view.getUint16(offset); offset += 2
    const interfaces: string[] = []
    const ifaceCount = view.getUint16(offset); offset += 2
    for (let i = 0; i < ifaceCount; i++) { interfaces.push(cpClassName(cp, view.getUint16(offset))); offset += 2 }
    const readMembers = (): ClassMember[] => {
      const count = view.getUint16(offset); offset += 2
      const members: ClassMember[] = []
      for (let i = 0; i < count; i++) {
        const flags = view.getUint16(offset); offset += 2
        const nameIndex = view.getUint16(offset); offset += 2
        const descriptorIndex = view.getUint16(offset); offset += 2
        const member: ClassMember = { flags, name: cpUtf8(cp, nameIndex), descriptor: cpUtf8(cp, descriptorIndex) }
        const attrCount = view.getUint16(offset); offset += 2
        for (let a = 0; a < attrCount; a++) {
          const attrName = cpUtf8(cp, view.getUint16(offset)); offset += 2
          const len = view.getUint32(offset); offset += 4
          const attrEnd = offset + len
          if (attrName === 'Code') {
            offset += 4
            const codeLength = view.getUint32(offset); offset += 4
            member.code = bytes.slice(offset, offset + codeLength)
          }
          offset = attrEnd
          if (offset > bytes.length) throw new Error('attribute exceeds file size')
        }
        members.push(member)
      }
      return members
    }
    const fields = readMembers()
    const methods = readMembers()
    const bootstrapMethods: number[][] = []
    const classAttrCount = view.getUint16(offset); offset += 2
    for (let i = 0; i < classAttrCount; i++) {
      const attrName = cpUtf8(cp, view.getUint16(offset)); offset += 2
      const len = view.getUint32(offset); offset += 4
      const attrEnd = offset + len
      if (attrName === 'BootstrapMethods') {
        const count = view.getUint16(offset); offset += 2
        for (let b = 0; b < count; b++) {
          offset += 2
          const argumentCount = view.getUint16(offset); offset += 2
          const argumentsList: number[] = []
          for (let argument = 0; argument < argumentCount; argument++) {
            argumentsList.push(view.getUint16(offset)); offset += 2
          }
          bootstrapMethods.push(argumentsList)
        }
      }
      offset = attrEnd
    }
    return {
      version: { major: view.getUint16(6), minor: view.getUint16(4) },
      cpCount: cpCount - 1, accessFlags,
      thisClass: cpClassName(cp, thisClassIdx),
      superClass: superClassIdx ? cpClassName(cp, superClassIdx) : '',
      interfaces, fields, methods, cp, bootstrapMethods,
    }
  } catch (e) { return `Parse error: ${e instanceof Error ? e.message : String(e)}` }
}

function methodLocalNames(method: ClassMember): Map<number, string> {
  const locals = new Map<number, string>()
  let slot = method.flags & 0x0008 ? 0 : 1
  parseMethodDescriptor(method.descriptor).params.forEach((type, index) => {
    locals.set(slot, `arg${index}`)
    slot += type === 'long' || type === 'double' ? 2 : 1
  })
  return locals
}

function popArguments(stack: string[], count: number): string[] {
  const args: string[] = []
  for (let i = 0; i < count; i++) args.unshift(stack.pop() ?? '?')
  return args
}

function concatExpression(recipe: string, values: string[]): string {
  const parts = recipe.split('\u0001')
  const expression: string[] = []
  parts.forEach((part, index) => {
    if (part) expression.push(quoteJava(part))
    if (index < values.length) expression.push(values[index])
  })
  return expression.join(' + ') || '""'
}

function decompileMethodBody(method: ClassMember, structure: ClassStructure): string[] {
  const code = method.code
  if (!code?.length) return ['/* no bytecode body available */']
  const cp = structure.cp
  const locals = methodLocalNames(method)
  const stack: string[] = []
  const lines: string[] = []
  const localValue = (slot: number) => slot === 0 && !(method.flags & 0x0008) ? 'this' : (locals.get(slot) ?? `local${slot}`)
  const pushBinary = (operator: string) => {
    const right = stack.pop() ?? '?'
    const left = stack.pop() ?? '?'
    stack.push(`(${left} ${operator} ${right})`)
  }
  const readIndex = (pos: number) => (code[pos] << 8) | code[pos + 1]
  const simpleOwner = (owner: string) => owner.includes('.') ? owner.slice(owner.lastIndexOf('.') + 1) : owner
  let pos = 0
  let unsupported = ''
  while (pos < code.length) {
    const opStart = pos
    const op = code[pos++]
    if (op >= 0x1a && op <= 0x1d) { stack.push(localValue(op - 0x1a)); continue } // iload_0-3
    if (op >= 0x1e && op <= 0x25) { stack.push(localValue((op - 0x1e) % 4)); continue } // lload_0-3, fload_0-3
    if (op >= 0x26 && op <= 0x29) { stack.push(localValue(op - 0x26)); continue }  // dload_0-3
    if (op >= 0x2a && op <= 0x2d) { stack.push(localValue(op - 0x2a)); continue }  // aload_0-3
    if (op >= 0x3b && op <= 0x4e) { // *store_0-3 (istore, lstore, fstore, dstore, astore)
      const slot = (op - 0x3b) % 4
      const value = stack.pop() ?? '?'
      if (!value.startsWith('__')) lines.push(`${localValue(slot)} = ${value};`)
      continue
    }
    switch (op) {
      case 0x02: stack.push('-1'); break
      case 0x03: case 0x04: case 0x05: case 0x06: case 0x07: case 0x08: stack.push(String(op - 0x03)); break
      case 0x0e: case 0x0f: stack.push(`${op - 0x0e}.0d`); break
      case 0x10: stack.push(String((code[pos++] << 24) >> 24)); break
      case 0x11: {
        const value = (readIndex(pos) << 16) >> 16
        pos += 2
        stack.push(String(value))
        break
      }
      case 0x12: stack.push(cpValue(cp, code[pos++])); break
      case 0x13: case 0x14: stack.push(cpValue(cp, readIndex(pos))); pos += 2; break
      case 0x15: case 0x16: case 0x17: case 0x18: case 0x19: stack.push(localValue(code[pos++])); break
      // *store with byte index (istore, lstore, fstore, dstore, astore)
      case 0x36: case 0x37: case 0x38: case 0x39: case 0x3a: {
        const slot = code[pos++]
        const value = stack.pop() ?? '?'
        if (!value.startsWith('__')) lines.push(`${localValue(slot)} = ${value};`)
        break
      }
      // stack ops
      case 0x57: { // pop — emit void calls left on stack
        const val = stack.pop()
        if (val && !val.startsWith('__') && val.includes('(')) lines.push(`${val};`)
        break
      }
      case 0x58: stack.pop(); stack.pop(); break // pop2
      case 0x59: { // dup — track new-object markers for constructor reconstruction
        const top = stack[stack.length - 1]
        stack.push(top?.startsWith('__NEW__:') ? `__DUP__:${top.slice(8)}` : (top ?? '?'))
        break
      }
      // arithmetic (all four JVM types: int, long, float, double)
      case 0x60: case 0x61: case 0x62: case 0x63: pushBinary('+'); break
      case 0x64: case 0x65: case 0x66: case 0x67: pushBinary('-'); break
      case 0x68: case 0x69: case 0x6a: case 0x6b: pushBinary('*'); break
      case 0x6c: case 0x6d: case 0x6e: case 0x6f: pushBinary('/'); break
      case 0x70: case 0x71: pushBinary('%'); break
      case 0x74: case 0x75: case 0x76: case 0x77: { // *neg
        const val = stack.pop() ?? '?'
        stack.push(`-${val}`)
        break
      }
      case 0x84: { // iinc local, delta
        const slot = code[pos++]
        const delta = (code[pos++] << 24) >> 24
        const name = localValue(slot)
        if (delta === 1) lines.push(`${name}++;`)
        else if (delta === -1) lines.push(`${name}--;`)
        else lines.push(`${name} += ${delta};`)
        break
      }
      case 0x99: case 0x9a: {
        const condition = stack.pop() ?? '?'
        const branchTarget = opStart + ((readIndex(pos) << 16) >> 16)
        pos += 2
        const fallValue = code[pos] === 0x04 ? true : code[pos] === 0x03 ? false : undefined
        const branchValue = code[branchTarget] === 0x04 ? true : code[branchTarget] === 0x03 ? false : undefined
        const hasBooleanJoin = fallValue != null && branchValue != null && code[pos + 1] === 0xa7 && code[branchTarget + 1] === 0xac
        if (!hasBooleanJoin) { unsupported = `branch opcode 0x${op.toString(16)}`; pos = code.length; break }
        const isZeroWhenTrue = op === 0x99
        const trueWhenZero = isZeroWhenTrue ? branchValue : fallValue
        lines.push(`return ${condition} ${trueWhenZero ? '==' : '!='} 0;`)
        pos = code.length
        break
      }
      // single-value comparisons vs zero (iflt, ifge, ifgt, ifle)
      case 0x9b: case 0x9c: case 0x9d: case 0x9e: {
        const val = stack.pop() ?? '?'
        const cmpOps = ['< 0', '>= 0', '> 0', '<= 0']
        pos += 2
        lines.push(`/* if (${val} ${cmpOps[op - 0x9b]}) */`)
        break
      }
      // two-value int comparisons (if_icmp*)
      case 0x9f: case 0xa0: case 0xa1: case 0xa2: case 0xa3: case 0xa4: {
        const right = stack.pop() ?? '?'; const left = stack.pop() ?? '?'
        const cmpOps = ['==', '!=', '<', '>=', '>', '<=']
        pos += 2
        lines.push(`/* if (${left} ${cmpOps[op - 0x9f]} ${right}) */`)
        break
      }
      case 0xa5: case 0xa6: {
        const right = stack.pop() ?? '?'; const left = stack.pop() ?? '?'
        pos += 2
        lines.push(`/* if (${left} ${op === 0xa5 ? '==' : '!='} ${right}) */`)
        break
      }
      case 0xa7: pos += 2; break // goto — skip branch offset
      case 0xac: case 0xad: case 0xae: case 0xaf: case 0xb0:
        lines.push(`return ${stack.pop() ?? '?'};`)
        break
      case 0xb1:
        break
      // field access
      case 0xb2: { // getstatic
        const member = cpMember(cp, readIndex(pos)); pos += 2
        stack.push(`${simpleOwner(member.owner)}.${member.name}`)
        break
      }
      case 0xb3: { // putstatic
        const member = cpMember(cp, readIndex(pos)); pos += 2
        lines.push(`${simpleOwner(member.owner)}.${member.name} = ${stack.pop() ?? '?'};`)
        break
      }
      case 0xb4: { // getfield
        const member = cpMember(cp, readIndex(pos)); pos += 2
        const recv = stack.pop() ?? 'this'
        stack.push(recv === 'this' ? member.name : `${recv}.${member.name}`)
        break
      }
      case 0xb5: { // putfield
        const member = cpMember(cp, readIndex(pos)); pos += 2
        const value = stack.pop() ?? '?'
        const recv = stack.pop() ?? 'this'
        lines.push(`${recv === 'this' ? 'this.' : `${recv}.`}${member.name} = ${value};`)
        break
      }
      case 0xb6: case 0xb7: case 0xb8: {
        const member = cpMember(cp, readIndex(pos)); pos += 2
        const signature = parseMethodDescriptor(member.descriptor)
        const args = popArguments(stack, signature.params.length)
        if (member.name === '<init>') {
          const recv = stack.pop() ?? 'this'
          if (typeof recv === 'string' && recv.startsWith('__DUP__:')) {
            // new X(args) — resolve the __NEW__:X placeholder into the full constructor expression
            const className = recv.slice(8)
            const topIdx = stack.length - 1
            if (stack[topIdx]?.startsWith('__NEW__:')) {
              stack[topIdx] = `new ${simpleOwner(className)}(${args.join(', ')})`
            } else {
              stack.push(`new ${simpleOwner(className)}(${args.join(', ')})`)
            }
          } else if (recv === 'this') {
            if (member.owner !== 'java.lang.Object') lines.push(`super(${args.join(', ')});`)
          } else {
            lines.push(`${recv}.${simpleOwner(member.owner)}(${args.join(', ')});`)
          }
          break
        }
        const receiver = op === 0xb8 ? simpleOwner(member.owner) : (stack.pop() ?? 'this')
        const call = `${receiver}.${member.name}(${args.join(', ')})`
        if (signature.returnType === 'void') lines.push(`${call};`)
        else stack.push(call)
        break
      }
      case 0xba: {
        const dynamic = cp[readIndex(pos)]
        pos += 4
        const member = cpNameAndType(cp, dynamic?.nameAndTypeIndex ?? 0)
        const args = popArguments(stack, parseMethodDescriptor(member.descriptor).params.length)
        if (member.name === 'makeConcatWithConstants') {
          const bootstrap = structure.bootstrapMethods[dynamic?.bootstrapMethodAttrIndex ?? -1]
          const recipeEntry = bootstrap?.[0] ? cp[bootstrap[0]] : null
          const recipe = recipeEntry?.tag === 8 ? cpUtf8(cp, recipeEntry.nameIndex ?? 0) : '\u0001'.repeat(args.length)
          stack.push(concatExpression(recipe, args))
        } else {
          stack.push(`${member.name}(${args.join(', ')})`)
        }
        break
      }
      case 0xbb: { // new — push marker; dup+invokespecial<init> resolves it
        const className = cpClassName(cp, readIndex(pos)); pos += 2
        stack.push(`__NEW__:${className}`)
        break
      }
      case 0xbf: { // athrow
        lines.push(`throw ${stack.pop() ?? '?'};`)
        pos = code.length
        break
      }
      case 0xc0: { // checkcast
        const className = cpClassName(cp, readIndex(pos)); pos += 2
        const val = stack.pop() ?? '?'
        stack.push(`((${simpleOwner(className)}) ${val})`)
        break
      }
      case 0xc1: { // instanceof
        const className = cpClassName(cp, readIndex(pos)); pos += 2
        stack.push(`${stack.pop() ?? '?'} instanceof ${simpleOwner(className)}`)
        break
      }
      case 0xc6: case 0xc7: { // ifnull, ifnonnull
        const val = stack.pop() ?? '?'
        pos += 2
        lines.push(`/* if (${val} ${op === 0xc6 ? '==' : '!='} null) */`)
        break
      }
      default:
        unsupported = `opcode 0x${op.toString(16).padStart(2, '0')} at byte ${opStart}`
        pos = code.length
    }
  }
  if (unsupported) lines.push(`/* Unsupported bytecode: ${unsupported} */`)
  return lines.length ? lines : []
}

function renderClassSkeleton(s: ClassStructure): string {
  const jvRaw = javaVersionName(s.version.major).trim()
  const jvLabel = jvRaw ? jvRaw.slice(1, -1) : `major ${s.version.major}, minor ${s.version.minor}`
  const lines: string[] = [
    `// ${jvLabel}`,
    `// Constant pool: ${s.cpCount} entries — ${s.fields.length} field(s), ${s.methods.length} method(s)`,
    '',
  ]
  const simpleName = s.thisClass.includes('.')
    ? s.thisClass.slice(s.thisClass.lastIndexOf('.') + 1) : s.thisClass
  const pkg = s.thisClass.includes('.')
    ? s.thisClass.slice(0, s.thisClass.lastIndexOf('.')) : ''
  if (pkg) { lines.push(`package ${pkg};`); lines.push('') }
  const superPart = s.superClass && s.superClass !== 'Object' && s.superClass !== 'java.lang.Object'
    ? ` extends ${s.superClass}` : ''
  const implPart = s.interfaces.length ? ` implements ${s.interfaces.join(', ')}` : ''
  lines.push(`${decodeClassModifiers(s.accessFlags)} ${simpleName}${superPart}${implPart} {`)
  if (s.fields.length) {
    lines.push('')
    for (const f of s.fields) {
      const mods = decodeMemberModifiers(f.flags, false)
      const { type } = jvmTypeToJava(f.descriptor)
      lines.push(`  ${mods ? mods + ' ' : ''}${type} ${f.name};`)
    }
  }
  if (s.methods.length) {
    lines.push('')
    for (const m of s.methods) {
      if (m.name === '<clinit>') { lines.push(`  static { /* static initializer */ }`); continue }
      const mods = decodeMemberModifiers(m.flags, true)
      const { params, returnType } = parseMethodDescriptor(m.descriptor)
      const paramStr = params.map((p, i) => `${p} arg${i}`).join(', ')
      const isAbstract = !!(m.flags & 0x0400)
      const isNative = !!(m.flags & 0x0100)
      if (m.name === '<init>') {
        const bodyLines = decompileMethodBody(m, s)
        lines.push(`  ${mods ? mods + ' ' : ''}${simpleName}(${paramStr}) {${bodyLines.length ? '' : ' }'}`)
        bodyLines.forEach((line) => lines.push(`    ${line}`))
        if (bodyLines.length) lines.push('  }')
      } else {
        if (isAbstract || isNative) {
          lines.push(`  ${mods ? mods + ' ' : ''}${returnType} ${m.name}(${paramStr});`)
        } else {
          lines.push(`  ${mods ? mods + ' ' : ''}${returnType} ${m.name}(${paramStr}) {`)
          decompileMethodBody(m, s).forEach((line) => lines.push(`    ${line}`))
          lines.push('  }')
        }
      }
    }
  }
  lines.push('}')
  return lines.join('\n')
}

function renderClassDetails(s: ClassStructure): string {
  const lines = [
    `Version: major ${s.version.major}, minor ${s.version.minor}${javaVersionName(s.version.major)}`,
    `Constant pool entries: ${s.cpCount}`,
    `Access flags: 0x${s.accessFlags.toString(16).padStart(4, '0')} (${decodeClassModifiers(s.accessFlags)})`,
    `Class: ${s.thisClass}`,
    `Extends: ${s.superClass || '(none)'}`,
  ]
  if (s.interfaces.length) lines.push(`Implements: ${s.interfaces.join(', ')}`)
  lines.push(`\nFields: ${s.fields.length}`)
  for (const f of s.fields.slice(0, 30)) {
    const mods = decodeMemberModifiers(f.flags, false)
    const { type } = jvmTypeToJava(f.descriptor)
    lines.push(`  [${mods || 'package'}] ${type} ${f.name}  (raw: ${f.descriptor})`)
  }
  if (s.fields.length > 30) lines.push(`  ... ${s.fields.length - 30} more`)
  lines.push(`\nMethods: ${s.methods.length}`)
  for (const m of s.methods.slice(0, 30)) {
    const mods = decodeMemberModifiers(m.flags, true)
    const { params, returnType } = parseMethodDescriptor(m.descriptor)
    const sig = m.name === '<init>' || m.name === '<clinit>'
      ? `${m.name}(${params.join(', ')})`
      : `${returnType} ${m.name}(${params.join(', ')})`
    lines.push(`  [${mods || 'package'}] ${sig}  (raw: ${m.descriptor})`)
  }
  if (s.methods.length > 30) lines.push(`  ... ${s.methods.length - 30} more`)
  return lines.join('\n')
}

export function classInspect(hex: string, mode: 'skeleton' | 'details'): string {
  const cleanHex = hex.replace(/[^0-9a-f]/gi, '')
  if (cleanHex.slice(0, 8).toUpperCase() !== 'CAFEBABE') {
    return `Magic: ${cleanHex.slice(0, 8) || '(empty)'} — expected CAFEBABE\nNot a valid Java class file.`
  }
  const bytes = new Uint8Array(cleanHex.match(/.{1,2}/g)?.map((b) => Number.parseInt(b, 16)) ?? [])
  const result = parseClassStructure(bytes)
  if (typeof result === 'string') return result
  return mode === 'skeleton' ? renderClassSkeleton(result) : renderClassDetails(result)
}
