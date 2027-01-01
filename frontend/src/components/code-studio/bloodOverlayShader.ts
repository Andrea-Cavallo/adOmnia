/**
 * Blood running down the window: a film along the top edge, drips hanging from it and drops that let go and
 * leave a wet trail. Everything is one distance field (CSS pixels, y grows downward), lit from its slope.
 * The output is premultiplied and mostly transparent, so the code under it stays readable.
 */
export const BLOOD_FRAGMENT = `#version 300 es
precision highp float;
uniform vec2 size;
uniform float pixelRatio;
uniform float time;
uniform float amount;
out vec4 fragColor;

const float FAR = 1e4;

float random(vec2 cell) {
  vec3 mixed = fract(vec3(cell.xyx) * vec3(0.1231, 0.1127, 0.0973));
  mixed += dot(mixed, mixed.yzx + 31.32);
  return fract((mixed.x + mixed.y) * mixed.z);
}

float wave(float x) {
  float cell = floor(x);
  float part = fract(x);
  return mix(random(vec2(cell, 7.0)), random(vec2(cell + 1.0, 7.0)), part * part * (3.0 - 2.0 * part));
}

// Joins two shapes with a neck of liquid instead of a crease.
float join(float a, float b, float neck) {
  float blend = max(neck - abs(a - b), 0.0) / neck;
  return min(a, b) - blend * blend * neck * 0.25;
}

float strand(vec2 point, float x, float top, float bottom, float wide, float thin) {
  float along = clamp((point.y - top) / max(bottom - top, 1.0), 0.0, 1.0);
  float stem = length(vec2(point.x - x, point.y - clamp(point.y, top, bottom))) - mix(wide, thin, along);
  return stem;
}

float bead(vec2 point, vec2 center, float radius) {
  vec2 away = point - center;
  away.y *= away.y < 0.0 ? 0.62 : 1.0;
  return length(away) - radius;
}

float filmEdge(float x) {
  return amount * (9.0 + 15.0 * wave(x * 0.011) + 9.0 * wave(x * 0.037 + 40.0)) - 6.0 * (1.0 - amount);
}

float drips(vec2 point) {
  float field = FAR;
  float lane = floor(point.x / 38.0);
  for (float near = -1.0; near <= 1.0; near++) {
    float id = lane + near;
    float luck = random(vec2(id, 1.0));
    if (luck < 0.38) continue;
    float x = (id + 0.25 + 0.5 * random(vec2(id, 2.0))) * 38.0;
    float reach = (14.0 + 120.0 * pow(random(vec2(id, 3.0)), 2.4)) * amount * (1.0 + 0.07 * sin(time * 0.6 + luck * 40.0));
    float bottom = filmEdge(x) + reach;
    float radius = 2.4 + 3.2 * random(vec2(id, 4.0));
    float shape = join(strand(point, x, 0.0, bottom, radius * 1.15, radius * 0.5), bead(point, vec2(x, bottom), radius), 5.0);
    field = min(field, shape);
  }
  return field;
}

// Drops of one size. Each lane lets one go, waits, and starts again somewhere else in the lane.
float runs(vec2 point, float layer, float width, float radius, float period) {
  float field = FAR;
  float lane = floor(point.x / width);
  for (float near = -1.0; near <= 1.0; near++) {
    vec2 id = vec2(lane + near, layer * 17.0);
    float clock = time / (period * (0.75 + 0.6 * random(id + 1.0))) + random(id + 2.0);
    float turn = floor(clock);
    float part = clock - turn;
    vec2 drop = id + vec2(0.0, turn * 3.1);
    if (random(drop + 3.0) > 0.62) continue;
    // It clings, slides, clings again.
    float fall = part * part * 0.55 + part * 0.45 + 0.028 * sin(part * 21.0 + random(drop) * 6.28);
    float y = fall * (size.y + 260.0) - 20.0;
    float sway = 7.0 * (wave(point.y * 0.012 + random(drop + 4.0) * 90.0) - 0.5);
    float x = (lane + near + 0.2 + 0.6 * random(drop + 5.0)) * width + sway;
    float bulk = radius * (0.7 + 0.6 * random(drop + 6.0));
    float tail = max(y - 150.0 - 260.0 * random(drop + 7.0), 0.0);
    float shape = join(strand(point, x, tail, y, 0.2, bulk * 0.62), bead(point, vec2(x, y), bulk), 7.0);
    field = min(field, shape);
  }
  return field;
}

float blood(vec2 point) {
  float field = point.y - filmEdge(point.x);
  field = join(field, drips(point), 14.0);
  field = join(field, runs(point, 1.0, 172.0, 6.4, 13.0), 10.0);
  field = join(field, runs(point, 2.0, 96.0, 4.0, 9.0), 7.0);
  return min(field, runs(point, 3.0, 61.0, 2.3, 17.0));
}

float heightOf(float field) {
  float inside = clamp(-field / 6.5, 0.0, 1.0);
  return sqrt(inside * (2.0 - inside)) * 5.2;
}

void main() {
  vec2 point = vec2(gl_FragCoord.x, size.y * pixelRatio - gl_FragCoord.y) / pixelRatio;
  float fade = smoothstep(0.0, 0.45, amount);

  // The corners darken and breathe with a slow heartbeat.
  float beat = fract(time * 0.95);
  float thump = exp(-beat * 7.0) + 0.55 * exp(-pow((beat - 0.27) * 12.0, 2.0));
  vec2 corner = (point / size - 0.5) * 2.0;
  float rim = smoothstep(0.72, 1.45, length(corner * vec2(0.95, 1.0)));
  float shade = rim * (0.26 + 0.12 * thump) * amount;
  vec4 color = vec4(vec3(0.34, 0.0, 0.012) * shade, shade);

  float field = blood(point);
  float shadow = 0.34 * (1.0 - smoothstep(-2.0, 7.0, blood(point - vec2(2.0, 3.5)))) * fade;
  color = vec4(color.rgb * (1.0 - shadow), shadow + color.a * (1.0 - shadow));

  float cover = clamp(0.5 - field * pixelRatio, 0.0, 1.0);
  if (cover > 0.0) {
    float height = heightOf(field);
    vec2 slope = vec2(heightOf(blood(point + vec2(1.0, 0.0))), heightOf(blood(point + vec2(0.0, 1.0)))) - height;
    vec3 normal = normalize(vec3(-slope, 0.85));
    float depth = height / 5.2;
    vec3 body = mix(vec3(0.68, 0.014, 0.022), vec3(0.36, 0.0, 0.014), depth);
    body *= 0.72 + 0.4 * clamp(dot(normal, normalize(vec3(-0.5, -0.65, 0.6))), 0.0, 1.0);
    // Light that crossed the drop comes out on the far side.
    body += vec3(0.34, 0.015, 0.02) * pow(clamp(dot(normal.xy, vec2(0.55, 0.8)), 0.0, 1.0), 2.0);
    float gloss = pow(clamp(dot(normal, normalize(vec3(-0.42, -0.58, 1.0))), 0.0, 1.0), 24.0);
    float glint = pow(clamp(dot(normal, normalize(vec3(0.6, -0.2, 0.8))), 0.0, 1.0), 20.0);
    float wet = smoothstep(0.1, 0.6, depth);
    body += (vec3(1.0, 0.93, 0.9) * gloss * 0.8 + vec3(1.0, 0.5, 0.45) * glint * 0.16) * wet;
    float alpha = cover * mix(0.78, 0.95, depth) * fade;
    color = vec4(min(body, 1.0) * alpha + color.rgb * (1.0 - alpha), alpha + color.a * (1.0 - alpha));
  }
  fragColor = color;
}`
