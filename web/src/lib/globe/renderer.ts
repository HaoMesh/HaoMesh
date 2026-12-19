import { buildGlobeTextures, type GlobeTextures } from "./textures"
import {
  arcPoint,
  clamp,
  lookAt,
  lonLatToVec3,
  multiply,
  orbitEye,
  perspective,
  type Vec3,
} from "./math"

const SPHERE_SEGMENTS = 96
const SPHERE_RINGS = 64
const ARC_SEGMENTS = 64

const VERT_SPHERE = `#version 300 es
in vec3 aPos;
uniform mat4 uViewProj;
out vec3 vPos;
void main() {
  vPos = aPos;
  gl_Position = uViewProj * vec4(aPos, 1.0);
}`

const FRAG_SPHERE = `#version 300 es
precision highp float;
precision highp sampler2D;
in vec3 vPos;
out vec4 outColor;

uniform sampler2D uLand;    // coast distance field (R8, 127.5 = coastline)
uniform sampler2D uBorders; // border distance (R8, 255 = on border)
uniform sampler2D uLandMask; // land coverage (R8, 255 = land)
uniform sampler2D uCountries; // country index per texel (R8)
uniform float uHoverIndex;    // country index under the pointer (0 = none)
uniform float uHasHover;
uniform vec3 uHoverColor;
uniform vec3 uEye;
uniform vec3 uSun;
uniform vec3 uOcean, uLandFill, uCoast, uBorder, uRim, uGraticule;
uniform float uHasSun;

const float PI = 3.141592653589793;
const float TAU = 6.283185307179586;
const float LAND_RANGE = 16.0;
const float BORDER_RANGE = 8.0;

void main() {
  vec3 n = normalize(vPos);
  float lat = asin(clamp(n.y, -1.0, 1.0));
  float lon = atan(n.x, n.z);
  vec2 uv = vec2(lon / TAU + 0.5, 0.5 - lat / PI);

  vec2 uvA = vec2(fract(uv.x + 0.5) - 0.5, uv.y);
  vec2 dx = dFdx(uv), dy = dFdy(uv);
  vec2 dxA = dFdx(uvA), dyA = dFdy(uvA);
  if (abs(dxA.x) + abs(dyA.x) < abs(dx.x) + abs(dy.x)) { dx = dxA; dy = dyA; }
  float fwLat = (abs(dx.y) + abs(dy.y)) * PI;
  float fwLon = (abs(dx.x) + abs(dy.x)) * TAU * cos(lat);

  vec3 V = normalize(uEye - vPos);
  float NdotV = max(dot(n, V), 0.0);
  float day = 1.0;
  if (uHasSun > 0.5) {
    float NdotL = dot(n, uSun);
    day = smoothstep(-0.12, 0.35, NdotL);
  }

  float sd = (textureGrad(uLand, uv, dx, dy).r * 255.0 - 127.5) / 127.5 * LAND_RANGE;
  float sdW = max(fwidth(sd), 1e-3);
  float land = smoothstep(-sdW, sdW, sd);

  vec3 col = uOcean;
  // Subtle shelf glow just off the coast (neutral, matches the grey palette).
  col += uCoast * 0.06 * exp(min(sd, 0.0) * 0.18) * (1.0 - land);

  // Graticule every 15 degrees.
  vec2 g15 = vec2(lat, lon) / (PI / 12.0);
  vec2 gw = vec2(fwLat, fwLon / max(cos(lat), 0.05)) / (PI / 12.0);
  vec2 gd = abs(fract(g15 + 0.5) - 0.5) / max(gw, vec2(1e-4));
  float grat = 1.0 - smoothstep(0.0, 1.2, min(gd.x, gd.y));
  col = mix(col, uGraticule, grat * 0.35 * (1.0 - land * 0.85));

  col = mix(col, uLandFill, land);

  // Hovered country: amber wash + brighter interior so it reads from afar.
  float hovered = 0.0;
  if (uHasHover > 0.5) {
    float cid = floor(textureGrad(uCountries, uv, dx, dy).r * 255.0 + 0.5);
    hovered = step(abs(cid - uHoverIndex), 0.5) * land;
  }
  col = mix(col, uHoverColor, hovered * 0.58);

  // Coastline: crisp anti-aliased line plus a soft glow.
  float coast = 1.0 - smoothstep(0.0, sdW * 1.6 + 0.25, abs(sd));
  col = mix(col, uCoast, coast * mix(0.75, 1.0, day));
  col += uCoast * exp(-abs(sd) * 0.35) * 0.16;

  // Borders: wider (≈2.5 texels) and brighter than a hairline so country
  // shapes stay distinguishable on the lit and shadowed sides of the sphere.
  float bd = textureGrad(uBorders, uv, dx, dy).r * BORDER_RANGE;
  float border = (1.0 - smoothstep(0.35, 2.7, bd)) * land;
  col = mix(col, uBorder, border * 0.95);
  // Hovered country also gets an amber inner rim along its borders.
  col = mix(col, uHoverColor, border * hovered * 0.9);

  // Limb darkening and a thin atmosphere rim.
  col *= mix(0.55, 1.0, pow(NdotV, 0.55));
  col += uRim * pow(1.0 - NdotV, 3.0) * 0.55;

  outColor = vec4(col, 1.0);
}`

const VERT_ARC = `#version 300 es
in vec3 aPos;
in float aT;
in float aSeed;
uniform mat4 uViewProj;
uniform float uTime;
uniform float uGrowth;
out float vT;
out float vSeed;
void main() {
  vT = aT;
  vSeed = aSeed;
  gl_Position = uViewProj * vec4(aPos, 1.0);
}`

const FRAG_ARC = `#version 300 es
precision highp float;
in float vT;
in float vSeed;
out vec4 outColor;
uniform vec3 uColor;
uniform float uTime;
uniform float uGrow;

void main() {
  if (vT > uGrow) discard;
  // Short bright dash travelling from source to hub.
  float head = fract(uTime * 0.35 + vSeed);
  float dash = 1.0 - smoothstep(0.0, 0.16, abs(vT - head));
  float base = 0.16 + 0.1 * sin(vT * 12.0 - uTime * 1.6 + vSeed * 6.28);
  float alpha = base + dash * 0.85;
  outColor = vec4(uColor * (0.7 + dash * 1.6), alpha);
}`

const VERT_POINT = `#version 300 es
in vec3 aPos;
in float aSize;
in float aSeed;
uniform mat4 uViewProj;
uniform float uPixelRatio;
uniform float uTime;
out float vSeed;
void main() {
  vSeed = aSeed;
  vec4 clip = uViewProj * vec4(aPos, 1.0);
  gl_Position = clip;
  float pulse = 0.85 + 0.15 * sin(uTime * 2.2 + aSeed * 6.28);
  gl_PointSize = aSize * uPixelRatio * pulse;
}`

const FRAG_POINT = `#version 300 es
precision highp float;
in float vSeed;
out vec4 outColor;
uniform vec3 uColor;
uniform float uTime;

void main() {
  vec2 d = gl_PointCoord - vec2(0.5);
  float r = length(d);
  if (r > 0.5) discard;
  // Soft core plus an expanding halo ring.
  float core = 1.0 - smoothstep(0.0, 0.28, r);
  float halo = smoothstep(0.5, 0.34, r) * 0.45;
  float ringPhase = fract(uTime * 0.55 + vSeed);
  float ring = (1.0 - smoothstep(0.0, 0.06, abs(r - ringPhase * 0.5))) * (1.0 - ringPhase) * 0.55;
  float alpha = clamp(core + halo + ring, 0.0, 1.0);
  outColor = vec4(uColor * (0.9 + core * 0.7), alpha);
}`

const VERT_STARS = `#version 300 es
in vec3 aPos;
in float aBright;
uniform mat4 uViewProj;
out float vBright;
void main() {
  vBright = aBright;
  gl_Position = uViewProj * vec4(aPos, 1.0);
}`

const FRAG_STARS = `#version 300 es
precision highp float;
in float vBright;
out vec4 outColor;
uniform vec3 uStarColor;
uniform float uStarAlpha;
void main() {
  outColor = vec4(uStarColor * vBright, vBright * uStarAlpha);
}`

export interface GlobeNode {
  code: string
  count: number
  lon: number
  lat: number
  hub?: boolean
}

export interface ProjectedNode {
  code: string
  count: number
  hub: boolean
  x: number
  y: number
  visible: boolean
}

export interface GlobePick {
  code: string
  lon: number
  lat: number
  /** Pointer position in canvas CSS pixels. */
  x: number
  y: number
}

export interface GlobeController {
  setNodes(nodes: GlobeNode[]): void
  projectNodes(): ProjectedNode[]
  /** Country under a client-space pointer position (ray-sphere pick). */
  pick(clientX: number, clientY: number): GlobePick | null
  /** Highlight one country by alpha-2 code; null clears the highlight. */
  setHover(code: string | null): void
  /** Switch the full colour palette (call when light/dark theme changes). */
  setPalette(next: GlobePalette): void
  resize(): void
  resetView(): void
  dispose(): void
}

interface ProgramBundle {
  program: WebGLProgram
  attribs: Record<string, number>
  uniforms: Record<string, WebGLUniformLocation | null>
}

function compile(gl: WebGL2RenderingContext, type: number, source: string) {
  const shader = gl.createShader(type)
  if (!shader) throw new Error("shader alloc failed")
  gl.shaderSource(shader, source)
  gl.compileShader(shader)
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    const log = gl.getShaderInfoLog(shader)
    gl.deleteShader(shader)
    throw new Error(`shader compile failed: ${log}`)
  }
  return shader
}

function createProgram(
  gl: WebGL2RenderingContext,
  vsSource: string,
  fsSource: string,
  attribs: string[],
  uniforms: string[],
): ProgramBundle {
  const vs = compile(gl, gl.VERTEX_SHADER, vsSource)
  const fs = compile(gl, gl.FRAGMENT_SHADER, fsSource)
  const program = gl.createProgram()
  if (!program) throw new Error("program alloc failed")
  gl.attachShader(program, vs)
  gl.attachShader(program, fs)
  for (const name of attribs) gl.bindAttribLocation(program, attribs.indexOf(name), name)
  gl.linkProgram(program)
  gl.deleteShader(vs)
  gl.deleteShader(fs)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    const log = gl.getProgramInfoLog(program)
    gl.deleteProgram(program)
    throw new Error(`program link failed: ${log}`)
  }
  const attribMap: Record<string, number> = {}
  for (const name of attribs) attribMap[name] = gl.getAttribLocation(program, name)
  const uniformMap: Record<string, WebGLUniformLocation | null> = {}
  for (const name of uniforms) uniformMap[name] = gl.getUniformLocation(program, name)
  return { program, attribs: attribMap, uniforms: uniformMap }
}

function sphereMesh(segments: number, rings: number) {
  const positions: number[] = []
  const indices: number[] = []
  for (let y = 0; y <= rings; y += 1) {
    const v = y / rings
    const theta = v * Math.PI
    const sinTheta = Math.sin(theta)
    const cosTheta = Math.cos(theta)
    for (let x = 0; x <= segments; x += 1) {
      const u = x / segments
      const phi = u * Math.PI * 2
      positions.push(sinTheta * Math.sin(phi), cosTheta, sinTheta * Math.cos(phi))
    }
  }
  for (let y = 0; y < rings; y += 1) {
    for (let x = 0; x < segments; x += 1) {
      const a = y * (segments + 1) + x
      const b = a + segments + 1
      indices.push(a, b, a + 1, a + 1, b, b + 1)
    }
  }
  return { positions: new Float32Array(positions), indices: new Uint32Array(indices) }
}

function textureFromBytes(
  gl: WebGL2RenderingContext,
  data: Uint8Array,
  width: number,
  height: number,
  format: number,
  filter: number,
) {
  const tex = gl.createTexture()
  if (!tex) throw new Error("texture alloc failed")
  gl.bindTexture(gl.TEXTURE_2D, tex)
  gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1)
  gl.texImage2D(gl.TEXTURE_2D, 0, format === gl.RED ? gl.R8 : format, width, height, 0, format, gl.UNSIGNED_BYTE, data)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, filter)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filter === gl.LINEAR_MIPMAP_LINEAR ? gl.LINEAR : filter)
  if (filter === gl.LINEAR_MIPMAP_LINEAR) gl.generateMipmap(gl.TEXTURE_2D)
  return tex
}

export type GlobeRgb = [number, number, number]

/** Theme-driven colours for every part of the WebGL globe. */
export interface GlobePalette {
  ocean: GlobeRgb
  landFill: GlobeRgb
  coast: GlobeRgb
  border: GlobeRgb
  rim: GlobeRgb
  graticule: GlobeRgb
  arc: GlobeRgb
  point: GlobeRgb
  hover: GlobeRgb
  star: GlobeRgb
  starAlpha: number
}

export const GLOBE_PALETTES: { light: GlobePalette; dark: GlobePalette } = {
  light: {
    ocean: [0.92, 0.945, 0.965],
    landFill: [0.78, 0.85, 0.9],
    coast: [0.2, 0.33, 0.42],
    border: [0.3, 0.43, 0.52],
    rim: [0.5, 0.63, 0.72],
    graticule: [0.8, 0.85, 0.89],
    arc: [0.08, 0.45, 0.78],
    point: [0.12, 0.36, 0.58],
    hover: [0.9, 0.48, 0.08],
    star: [0.55, 0.67, 0.8],
    starAlpha: 0.06,
  },
  dark: {
    ocean: [0.035, 0.047, 0.06],
    landFill: [0.115, 0.15, 0.19],
    coast: [0.74, 0.83, 0.9],
    border: [0.46, 0.58, 0.68],
    rim: [0.3, 0.42, 0.54],
    graticule: [0.15, 0.19, 0.24],
    arc: [0.42, 0.72, 0.95],
    point: [0.86, 0.93, 0.99],
    hover: [1.0, 0.72, 0.28],
    star: [0.78, 0.86, 0.96],
    starAlpha: 0.4,
  },
}

/**
 * Telluric-style WebGL2 globe: a dot-matrix Earth baked from Natural Earth
 * shapes, a China hub, and GPU-drawn arcs with travelling dashes. Everything
 * is drawn in one canvas; the DOM overlays around it carry the labels.
 */
export function createGlobe(canvas: HTMLCanvasElement, textures?: GlobeTextures): GlobeController {
  const context = canvas.getContext("webgl2", { antialias: true, alpha: true, premultipliedAlpha: false })
  if (!context) throw new Error("WebGL2 is not available")
  const gl: WebGL2RenderingContext = context

  const tex = textures ?? buildGlobeTextures()
  const landTex = textureFromBytes(gl, tex.coast, tex.width, tex.height, gl.RED, gl.LINEAR)
  const borderTex = textureFromBytes(gl, tex.borders, tex.width, tex.height, gl.RED, gl.LINEAR)
  const landMaskTex = textureFromBytes(gl, tex.land, tex.width, tex.height, gl.RED, gl.LINEAR)
  const countriesTex = textureFromBytes(gl, tex.countries, tex.width, tex.height, gl.RED, gl.NEAREST)

  const sphereProgram = createProgram(
    gl,
    VERT_SPHERE,
    FRAG_SPHERE,
    ["aPos"],
    [
      "uViewProj", "uLand", "uBorders", "uLandMask", "uCountries", "uHoverIndex", "uHasHover", "uHoverColor",
      "uEye", "uSun", "uOcean", "uLandFill", "uCoast", "uBorder", "uRim", "uGraticule", "uHasSun",
    ],
  )
  const arcProgram = createProgram(gl, VERT_ARC, FRAG_ARC, ["aPos", "aT", "aSeed"], ["uViewProj", "uTime", "uColor", "uGrow"])
  const pointProgram = createProgram(
    gl,
    VERT_POINT,
    FRAG_POINT,
    ["aPos", "aSize", "aSeed"],
    ["uViewProj", "uPixelRatio", "uTime", "uColor"],
  )
  const starProgram = createProgram(gl, VERT_STARS, FRAG_STARS, ["aPos", "aBright"], ["uViewProj", "uStarColor", "uStarAlpha"])

  // Sphere geometry.
  const mesh = sphereMesh(SPHERE_SEGMENTS, SPHERE_RINGS)
  const sphereVao = gl.createVertexArray()
  gl.bindVertexArray(sphereVao)
  const spherePos = gl.createBuffer()
  gl.bindBuffer(gl.ARRAY_BUFFER, spherePos)
  gl.bufferData(gl.ARRAY_BUFFER, mesh.positions, gl.STATIC_DRAW)
  gl.enableVertexAttribArray(0)
  gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 0, 0)
  const sphereIndex = gl.createBuffer()
  gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, sphereIndex)
  gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, mesh.indices, gl.STATIC_DRAW)
  gl.bindVertexArray(null)

  // Stars: a static field on a large sphere shell.
  const starCount = 900
  const starPositions = new Float32Array(starCount * 3)
  const starBright = new Float32Array(starCount)
  for (let i = 0; i < starCount; i += 1) {
    const u = Math.random()
    const v = Math.random()
    const theta = Math.acos(2 * u - 1)
    const phi = 2 * Math.PI * v
    const r = 18
    starPositions[i * 3] = r * Math.sin(theta) * Math.cos(phi)
    starPositions[i * 3 + 1] = r * Math.cos(theta)
    starPositions[i * 3 + 2] = r * Math.sin(theta) * Math.sin(phi)
    starBright[i] = 0.25 + Math.random() * 0.75
  }
  const starVao = gl.createVertexArray()
  gl.bindVertexArray(starVao)
  const starPosBuf = gl.createBuffer()
  gl.bindBuffer(gl.ARRAY_BUFFER, starPosBuf)
  gl.bufferData(gl.ARRAY_BUFFER, starPositions, gl.STATIC_DRAW)
  gl.enableVertexAttribArray(0)
  gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 0, 0)
  const starBrightBuf = gl.createBuffer()
  gl.bindBuffer(gl.ARRAY_BUFFER, starBrightBuf)
  gl.bufferData(gl.ARRAY_BUFFER, starBright, gl.STATIC_DRAW)
  gl.enableVertexAttribArray(1)
  gl.vertexAttribPointer(1, 1, gl.FLOAT, false, 0, 0)
  gl.bindVertexArray(null)

  // Dynamic buffers for arcs and points.
  const arcVao = gl.createVertexArray()
  const arcPosBuf = gl.createBuffer()
  const arcTmpBuf = gl.createBuffer()
  const arcSeedBuf = gl.createBuffer()
  gl.bindVertexArray(arcVao)
  gl.bindBuffer(gl.ARRAY_BUFFER, arcPosBuf)
  gl.enableVertexAttribArray(0)
  gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 0, 0)
  gl.bindBuffer(gl.ARRAY_BUFFER, arcTmpBuf)
  gl.enableVertexAttribArray(1)
  gl.vertexAttribPointer(1, 1, gl.FLOAT, false, 0, 0)
  gl.bindBuffer(gl.ARRAY_BUFFER, arcSeedBuf)
  gl.enableVertexAttribArray(2)
  gl.vertexAttribPointer(2, 1, gl.FLOAT, false, 0, 0)
  gl.bindVertexArray(null)

  const pointVao = gl.createVertexArray()
  const pointPosBuf = gl.createBuffer()
  const pointSizeBuf = gl.createBuffer()
  const pointSeedBuf = gl.createBuffer()
  gl.bindVertexArray(pointVao)
  gl.bindBuffer(gl.ARRAY_BUFFER, pointPosBuf)
  gl.enableVertexAttribArray(0)
  gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 0, 0)
  gl.bindBuffer(gl.ARRAY_BUFFER, pointSizeBuf)
  gl.enableVertexAttribArray(1)
  gl.vertexAttribPointer(1, 1, gl.FLOAT, false, 0, 0)
  gl.bindBuffer(gl.ARRAY_BUFFER, pointSeedBuf)
  gl.enableVertexAttribArray(2)
  gl.vertexAttribPointer(2, 1, gl.FLOAT, false, 0, 0)
  gl.bindVertexArray(null)

  let arcVertexCount = 0
  let pointCount = 0
  let nodes: GlobeNode[] = []
  let hub: GlobeNode | null = null

  const view = { yaw: 2.2, pitch: 0.42, distance: 2.9 }
  let dragging = false
  let lastPointer: [number, number] | null = null
  let autoRotate = true
  let hoverIndex = 0
  let hasHover = false
  let palette: GlobePalette = GLOBE_PALETTES.dark
  const setRgb = (loc: WebGLUniformLocation | null, rgb: GlobeRgb) => {
    if (loc) gl.uniform3f(loc, rgb[0], rgb[1], rgb[2])
  }
  let frame = 0
  let disposed = false

  function rebuildGeometry() {
    hub = nodes.find((node) => node.hub) ?? nodes[0] ?? null
    const others = nodes.filter((node) => node !== hub)
    const positions: number[] = []
    const ts: number[] = []
    const seeds: number[] = []
    if (hub) {
      const target = lonLatToVec3(hub.lon, hub.lat)
      others.forEach((node, index) => {
        const source = lonLatToVec3(node.lon, node.lat)
        const dot = clamp(source[0] * target[0] + source[1] * target[1] + source[2] * target[2], -1, 1)
        const ang = Math.acos(dot)
        const lift = Math.min(0.55, 0.1 + ang * 0.18)
        const seed = ((index * 0.6180339887) % 1) as number
        let previous: Vec3 | null = null
        for (let s = 0; s <= ARC_SEGMENTS; s += 1) {
          const t = s / ARC_SEGMENTS
          const point = arcPoint(source, target, lift, t)
          if (previous) {
            positions.push(...previous, ...point)
            ts.push((s - 1) / ARC_SEGMENTS, t)
            seeds.push(seed, seed)
          }
          previous = point
        }
      })
    }
    arcVertexCount = ts.length
    gl.bindBuffer(gl.ARRAY_BUFFER, arcPosBuf)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(positions), gl.DYNAMIC_DRAW)
    gl.bindBuffer(gl.ARRAY_BUFFER, arcTmpBuf)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(ts), gl.DYNAMIC_DRAW)
    gl.bindBuffer(gl.ARRAY_BUFFER, arcSeedBuf)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(seeds), gl.DYNAMIC_DRAW)

    const maxCount = Math.max(1, ...nodes.map((node) => node.count))
    const pointPositions: number[] = []
    const pointSizes: number[] = []
    const pointSeeds: number[] = []
    for (const node of nodes) {
      const p = lonLatToVec3(node.lon, node.lat)
      pointPositions.push(p[0], p[1], p[2])
      const weight = Math.sqrt(node.count / maxCount)
      pointSizes.push(node.hub ? 16 : 5 + weight * 10)
      pointSeeds.push((node.count % 17) / 17)
    }
    pointCount = nodes.length
    gl.bindBuffer(gl.ARRAY_BUFFER, pointPosBuf)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(pointPositions), gl.DYNAMIC_DRAW)
    gl.bindBuffer(gl.ARRAY_BUFFER, pointSizeBuf)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(pointSizes), gl.DYNAMIC_DRAW)
    gl.bindBuffer(gl.ARRAY_BUFFER, pointSeedBuf)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(pointSeeds), gl.DYNAMIC_DRAW)
  }

  function resize() {
    const dpr = Math.min(2, window.devicePixelRatio || 1)
    const width = Math.max(1, Math.floor(canvas.clientWidth * dpr))
    const height = Math.max(1, Math.floor(canvas.clientHeight * dpr))
    if (canvas.width !== width || canvas.height !== height) {
      canvas.width = width
      canvas.height = height
    }
  }

  function draw(timeMs: number) {
    if (disposed) return
    resize()
    const time = timeMs / 1000
    if (autoRotate && !dragging) view.yaw += 0.00045

    const dpr = Math.min(2, window.devicePixelRatio || 1)
    const aspect = canvas.width / Math.max(1, canvas.height)
    const proj = perspective((42 * Math.PI) / 180, aspect, 0.1, 100)
    const eye = orbitEye(view.yaw, view.pitch, view.distance)
    const viewMat = lookAt(eye, [0, 0, 0], [0, 1, 0])
    const viewProj = multiply(proj, viewMat)

    gl.viewport(0, 0, canvas.width, canvas.height)
    gl.clearColor(0, 0, 0, 0)
    gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
    gl.enable(gl.DEPTH_TEST)
    gl.enable(gl.BLEND)
    gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)

    // Stars behind the globe.
    gl.depthMask(false)
    gl.useProgram(starProgram.program)
    gl.uniformMatrix4fv(starProgram.uniforms.uViewProj, false, viewProj)
    setRgb(starProgram.uniforms.uStarColor, palette.star)
    gl.uniform1f(starProgram.uniforms.uStarAlpha, palette.starAlpha)
    gl.bindVertexArray(starVao)
    gl.drawArrays(gl.POINTS, 0, starCount)
    gl.bindVertexArray(null)

    // Globe.
    gl.depthMask(true)
    gl.useProgram(sphereProgram.program)
    gl.uniformMatrix4fv(sphereProgram.uniforms.uViewProj, false, viewProj)
    gl.uniform3fv(sphereProgram.uniforms.uEye, eye)
    gl.uniform1f(sphereProgram.uniforms.uHasSun, 0)
    gl.uniform3fv(sphereProgram.uniforms.uSun, lonLatToVec3(20 + Math.sin(time * 0.02) * 30, 12))
    setRgb(sphereProgram.uniforms.uOcean, palette.ocean)
    setRgb(sphereProgram.uniforms.uLandFill, palette.landFill)
    setRgb(sphereProgram.uniforms.uCoast, palette.coast)
    setRgb(sphereProgram.uniforms.uBorder, palette.border)
    gl.uniform1f(sphereProgram.uniforms.uHasHover, hasHover ? 1 : 0)
    gl.uniform1f(sphereProgram.uniforms.uHoverIndex, hoverIndex)
    setRgb(sphereProgram.uniforms.uHoverColor, palette.hover)
    setRgb(sphereProgram.uniforms.uRim, palette.rim)
    setRgb(sphereProgram.uniforms.uGraticule, palette.graticule)
    gl.activeTexture(gl.TEXTURE0)
    gl.bindTexture(gl.TEXTURE_2D, landTex)
    gl.uniform1i(sphereProgram.uniforms.uLand, 0)
    gl.activeTexture(gl.TEXTURE1)
    gl.bindTexture(gl.TEXTURE_2D, borderTex)
    gl.uniform1i(sphereProgram.uniforms.uBorders, 1)
    gl.activeTexture(gl.TEXTURE2)
    gl.bindTexture(gl.TEXTURE_2D, landMaskTex)
    gl.uniform1i(sphereProgram.uniforms.uLandMask, 2)
    gl.activeTexture(gl.TEXTURE3)
    gl.bindTexture(gl.TEXTURE_2D, countriesTex)
    gl.uniform1i(sphereProgram.uniforms.uCountries, 3)
    gl.bindVertexArray(sphereVao)
    gl.drawElements(gl.TRIANGLES, mesh.indices.length, gl.UNSIGNED_INT, 0)
    gl.bindVertexArray(null)

    // Arcs, drawn without depth writes so they float above the surface.
    gl.depthMask(false)
    if (arcVertexCount > 0) {
      gl.useProgram(arcProgram.program)
      gl.uniformMatrix4fv(arcProgram.uniforms.uViewProj, false, viewProj)
      gl.uniform1f(arcProgram.uniforms.uTime, time)
      gl.uniform1f(arcProgram.uniforms.uGrow, 1)
      setRgb(arcProgram.uniforms.uColor, palette.arc)
      gl.bindVertexArray(arcVao)
      gl.drawArrays(gl.LINES, 0, arcVertexCount)
      gl.bindVertexArray(null)
    }

    // Node markers.
    if (pointCount > 0) {
      gl.useProgram(pointProgram.program)
      gl.uniformMatrix4fv(pointProgram.uniforms.uViewProj, false, viewProj)
      gl.uniform1f(pointProgram.uniforms.uPixelRatio, dpr)
      gl.uniform1f(pointProgram.uniforms.uTime, time)
      setRgb(pointProgram.uniforms.uColor, palette.point)
      gl.bindVertexArray(pointVao)
      gl.drawArrays(gl.POINTS, 0, pointCount)
      gl.bindVertexArray(null)
    }
    gl.depthMask(true)

    frame = requestAnimationFrame(draw)
  }

  function onPointerDown(event: PointerEvent) {
    dragging = true
    autoRotate = false
    lastPointer = [event.clientX, event.clientY]
    canvas.setPointerCapture(event.pointerId)
  }
  function onPointerMove(event: PointerEvent) {
    if (!dragging || !lastPointer) return
    const dx = event.clientX - lastPointer[0]
    const dy = event.clientY - lastPointer[1]
    lastPointer = [event.clientX, event.clientY]
    view.yaw -= dx * 0.005
    view.pitch = clamp(view.pitch + dy * 0.004, -1.1, 1.1)
  }
  function onPointerUp(event: PointerEvent) {
    dragging = false
    lastPointer = null
    if (canvas.hasPointerCapture(event.pointerId)) canvas.releasePointerCapture(event.pointerId)
    window.setTimeout(() => {
      autoRotate = true
    }, 2600)
  }
  function onWheel(event: WheelEvent) {
    event.preventDefault()
    view.distance = clamp(view.distance + event.deltaY * 0.0016, 1.7, 6)
  }

  canvas.addEventListener("pointerdown", onPointerDown)
  canvas.addEventListener("pointermove", onPointerMove)
  canvas.addEventListener("pointerup", onPointerUp)
  canvas.addEventListener("pointercancel", onPointerUp)
  canvas.addEventListener("wheel", onWheel, { passive: false })

  frame = requestAnimationFrame(draw)

  return {
    setNodes(next: GlobeNode[]) {
      nodes = next
      rebuildGeometry()
    },
    resize,
    projectNodes() {
      const aspect = canvas.width / Math.max(1, canvas.height)
      const proj = perspective((42 * Math.PI) / 180, aspect, 0.1, 100)
      const eye = orbitEye(view.yaw, view.pitch, view.distance)
      const viewMat = lookAt(eye, [0, 0, 0], [0, 1, 0])
      const m = multiply(proj, viewMat)
      const eyeLen = Math.hypot(eye[0], eye[1], eye[2]) || 1
      const ex = eye[0] / eyeLen, ey = eye[1] / eyeLen, ez = eye[2] / eyeLen
      return nodes.map((node) => {
        const v = lonLatToVec3(node.lon, node.lat)
        const radius = 1.018
        const x = v[0] * radius, y = v[1] * radius, z = v[2] * radius
        const w = m[3] * x + m[7] * y + m[11] * z + m[15]
        const nx = (m[0] * x + m[4] * y + m[8] * z + m[12]) / w
        const ny = (m[1] * x + m[5] * y + m[9] * z + m[13]) / w
        const front = v[0] * ex + v[1] * ey + v[2] * ez > 0.02
        return {
          code: node.code,
          count: node.count,
          hub: node.hub === true,
          x: (nx * 0.5 + 0.5) * canvas.clientWidth,
          y: (0.5 - ny * 0.5) * canvas.clientHeight,
          visible: front && w > 0 && nx > -1.1 && nx < 1.1 && ny > -1.1 && ny < 1.1,
        }
      })
    },
    pick(clientX: number, clientY: number) {
      const rect = canvas.getBoundingClientRect()
      if (rect.width <= 0 || rect.height <= 0) return null
      const px = clientX - rect.left
      const py = clientY - rect.top
      if (px < 0 || py < 0 || px > rect.width || py > rect.height) return null
      const aspect = canvas.width / Math.max(1, canvas.height)
      const eye = orbitEye(view.yaw, view.pitch, view.distance)
      const eyeLen = Math.hypot(eye[0], eye[1], eye[2]) || 1
      const z: Vec3 = [eye[0] / eyeLen, eye[1] / eyeLen, eye[2] / eyeLen]
      // x = normalize(up × z), y = z × x — matches lookAt().
      let xLen = Math.hypot(z[2], z[0])
      const x: Vec3 = xLen > 1e-5 ? [z[2] / xLen, 0, -z[0] / xLen] : [1, 0, 0]
      const y: Vec3 = [z[1] * x[2] - z[2] * x[1], z[2] * x[0] - z[0] * x[2], z[0] * x[1] - z[1] * x[0]]
      const tanHalf = Math.tan((42 * Math.PI) / 180 / 2)
      const ndcX = (px / rect.width) * 2 - 1
      const ndcY = 1 - (py / rect.height) * 2
      const dir: Vec3 = [
        -z[0] + x[0] * ndcX * tanHalf * aspect + y[0] * ndcY * tanHalf,
        -z[1] + x[1] * ndcX * tanHalf * aspect + y[1] * ndcY * tanHalf,
        -z[2] + x[2] * ndcX * tanHalf * aspect + y[2] * ndcY * tanHalf,
      ]
      const dLen = Math.hypot(dir[0], dir[1], dir[2]) || 1
      dir[0] /= dLen
      dir[1] /= dLen
      dir[2] /= dLen
      const b = eye[0] * dir[0] + eye[1] * dir[1] + eye[2] * dir[2]
      const c = eye[0] * eye[0] + eye[1] * eye[1] + eye[2] * eye[2] - 1
      const disc = b * b - c
      if (disc < 0) return null
      const t = -b - Math.sqrt(disc)
      if (t <= 0) return null
      const p: Vec3 = [eye[0] + dir[0] * t, eye[1] + dir[1] * t, eye[2] + dir[2] * t]
      const lat = (Math.asin(clamp(p[1], -1, 1)) * 180) / Math.PI
      const lon = (Math.atan2(p[0], p[2]) * 180) / Math.PI
      const u = ((((lon + 180) % 360 + 360) % 360) / 360 * tex.width) | 0
      const v = ((((90 - lat) / 180) * tex.height) | 0)
      const idx = Math.min(tex.countries.length - 1, Math.max(0, v * tex.width + u))
      const code = tex.countryCodes[tex.countries[idx]] ?? ""
      if (!code) return null
      return { code: code.toUpperCase(), lon, lat, x: px, y: py }
    },
    setHover(code: string | null) {
      hoverIndex = 0
      hasHover = false
      if (code) {
        const upper = code.toUpperCase()
        const idx = tex.countryCodes.indexOf(upper)
        if (idx > 0) {
          hoverIndex = idx
          hasHover = true
          return
        }
        for (let i = 1; i < tex.countryCodes.length; i += 1) {
          if (tex.countryCodes[i].toUpperCase() === upper) {
            hoverIndex = i
            hasHover = true
            return
          }
        }
      }
    },
    setPalette(next: GlobePalette) {
      palette = next
    },
    resetView() {
      view.yaw = 2.2
      view.pitch = 0.42
      view.distance = 2.9
      autoRotate = true
    },
    dispose() {
      disposed = true
      cancelAnimationFrame(frame)
      canvas.removeEventListener("pointerdown", onPointerDown)
      canvas.removeEventListener("pointermove", onPointerMove)
      canvas.removeEventListener("pointerup", onPointerUp)
      canvas.removeEventListener("pointercancel", onPointerUp)
      canvas.removeEventListener("wheel", onWheel)
      gl.deleteProgram(sphereProgram.program)
      gl.deleteProgram(arcProgram.program)
      gl.deleteProgram(pointProgram.program)
      gl.deleteProgram(starProgram.program)
      gl.deleteTexture(landTex)
      gl.deleteTexture(borderTex)
      gl.deleteTexture(landMaskTex)
      gl.deleteTexture(countriesTex)
      gl.deleteBuffer(spherePos)
      gl.deleteBuffer(sphereIndex)
      gl.deleteBuffer(arcPosBuf)
      gl.deleteBuffer(arcTmpBuf)
      gl.deleteBuffer(arcSeedBuf)
      gl.deleteBuffer(pointPosBuf)
      gl.deleteBuffer(pointSizeBuf)
      gl.deleteBuffer(pointSeedBuf)
      gl.deleteBuffer(starPosBuf)
      gl.deleteBuffer(starBrightBuf)
      gl.deleteVertexArray(sphereVao)
      gl.deleteVertexArray(arcVao)
      gl.deleteVertexArray(pointVao)
      gl.deleteVertexArray(starVao)
    },
  }
}