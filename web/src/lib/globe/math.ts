/** Minimal vector / matrix helpers for the WebGL2 globe (no dependencies). */

export type Vec3 = [number, number, number]
export type Mat4 = Float32Array

export function lonLatToVec3(lon: number, lat: number): Vec3 {
  const phi = (lon * Math.PI) / 180
  const theta = (lat * Math.PI) / 180
  const cosTheta = Math.cos(theta)
  return [cosTheta * Math.sin(phi), Math.sin(theta), cosTheta * Math.cos(phi)]
}

export function perspective(fovRad: number, aspect: number, near: number, far: number): Mat4 {
  const f = 1 / Math.tan(fovRad / 2)
  const nf = 1 / (near - far)
  return new Float32Array([
    f / aspect, 0, 0, 0,
    0, f, 0, 0,
    0, 0, (far + near) * nf, -1,
    0, 0, 2 * far * near * nf, 0,
  ])
}

export function lookAt(eye: Vec3, target: Vec3, up: Vec3): Mat4 {
  const zx = eye[0] - target[0]
  const zy = eye[1] - target[1]
  const zz = eye[2] - target[2]
  let len = Math.hypot(zx, zy, zz) || 1
  const z: Vec3 = [zx / len, zy / len, zz / len]
  let xx = up[1] * z[2] - up[2] * z[1]
  let xy = up[2] * z[0] - up[0] * z[2]
  let xz = up[0] * z[1] - up[1] * z[0]
  len = Math.hypot(xx, xy, xz) || 1
  const x: Vec3 = [xx / len, xy / len, xz / len]
  const y: Vec3 = [
    z[1] * x[2] - z[2] * x[1],
    z[2] * x[0] - z[0] * x[2],
    z[0] * x[1] - z[1] * x[0],
  ]
  return new Float32Array([
    x[0], y[0], z[0], 0,
    x[1], y[1], z[1], 0,
    x[2], y[2], z[2], 0,
    -(x[0] * eye[0] + x[1] * eye[1] + x[2] * eye[2]),
    -(y[0] * eye[0] + y[1] * eye[1] + y[2] * eye[2]),
    -(z[0] * eye[0] + z[1] * eye[1] + z[2] * eye[2]),
    1,
  ])
}

export function multiply(a: Mat4, b: Mat4): Mat4 {
  const out = new Float32Array(16)
  for (let i = 0; i < 4; i += 1) {
    for (let j = 0; j < 4; j += 1) {
      let sum = 0
      for (let k = 0; k < 4; k += 1) sum += a[k * 4 + j] * b[i * 4 + k]
      out[i * 4 + j] = sum
    }
  }
  return out
}

/** Camera position on a sphere around the origin. */
export function orbitEye(yaw: number, pitch: number, distance: number): Vec3 {
  const cp = Math.cos(pitch)
  return [distance * cp * Math.sin(yaw), distance * Math.sin(pitch), distance * cp * Math.cos(yaw)]
}

export function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value))
}

/** Spherical interpolation used by both the GPU (mirrored in GLSL) and picking. */
export function arcPoint(a: Vec3, b: Vec3, lift: number, t: number): Vec3 {
  const dot = clamp(a[0] * b[0] + a[1] * b[1] + a[2] * b[2], -1, 1)
  const ang = Math.acos(dot)
  let p: Vec3
  if (ang < 1e-3) {
    p = a
  } else {
    const s = Math.sin(ang)
    const wa = Math.sin((1 - t) * ang) / s
    const wb = Math.sin(t * ang) / s
    p = [a[0] * wa + b[0] * wb, a[1] * wa + b[1] * wb, a[2] * wa + b[2] * wb]
  }
  const len = Math.hypot(p[0], p[1], p[2]) || 1
  const radius = 1 + lift * Math.sin(Math.PI * t)
  return [(p[0] / len) * radius, (p[1] / len) * radius, (p[2] / len) * radius]
}