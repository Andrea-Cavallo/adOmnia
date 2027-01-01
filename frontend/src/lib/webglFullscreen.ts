const VERTEX = `#version 300 es
in vec2 position;
void main() { gl_Position = vec4(position, 0.0, 1.0); }`

function compile(gl: WebGL2RenderingContext, type: number, source: string, label: string): WebGLShader | null {
  const shader = gl.createShader(type)
  if (!shader) return null
  gl.shaderSource(shader, source)
  gl.compileShader(shader)
  if (gl.getShaderParameter(shader, gl.COMPILE_STATUS)) return shader
  console.warn(`[${label}] shader:`, gl.getShaderInfoLog(shader))
  gl.deleteShader(shader)
  return null
}

/** A fragment shader over the whole canvas, already bound: set the uniforms and draw 3 vertices. Null when it cannot run. */
export function createFullscreenShader(gl: WebGL2RenderingContext, fragmentSource: string, label: string): { program: WebGLProgram; dispose: () => void } | null {
  const vertex = compile(gl, gl.VERTEX_SHADER, VERTEX, label)
  const fragment = compile(gl, gl.FRAGMENT_SHADER, fragmentSource, label)
  const program = gl.createProgram()
  if (!vertex || !fragment || !program) return null
  gl.attachShader(program, vertex)
  gl.attachShader(program, fragment)
  gl.linkProgram(program)
  gl.deleteShader(vertex)
  gl.deleteShader(fragment)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return null

  const buffer = gl.createBuffer()
  gl.bindBuffer(gl.ARRAY_BUFFER, buffer)
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW)
  const position = gl.getAttribLocation(program, 'position')
  gl.enableVertexAttribArray(position)
  gl.vertexAttribPointer(position, 2, gl.FLOAT, false, 0, 0)
  // oxlint-disable-next-line react/rules-of-hooks -- WebGL's useProgram, not a React hook
  gl.useProgram(program)
  return { program, dispose: () => { gl.deleteBuffer(buffer); gl.deleteProgram(program) } }
}
