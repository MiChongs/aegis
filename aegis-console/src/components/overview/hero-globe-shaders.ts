/*
 * 地球的着色器：地表、云层、大气各一层，共用同一套大气散射。
 *
 * 坐标一律以地球半径为 1，位置相对球心（uCenter）。大气厚度按真实比例放大约 2.5 倍：
 * 真实大气只有半径的 1.5%，在概览页那颗小地球上不到两个像素；垂直光学厚度保持真实值，
 * 所以正午偏蓝、晨昏线转橙红都是散射算出来的，没有单独的染色项。
 *
 * 三层都输出显示空间的预乘颜色，画布透明处直接透出页面底色，深浅两种主题通用。
 */

/** 大气外缘半径，外壳网格按它建 */
export const ATMOSPHERE_RADIUS = 1.036;
/** 云层所在的半径 */
export const CLOUD_RADIUS = 1.005;
/** 与 scripts/build-earth-textures.py 的 SLOPE_LIMIT 相同 */
const SLOPE_LIMIT = 0.12;

const scattering = /* glsl */ `
#define RAYLEIGH_HEIGHT 0.0045
#define MIE_HEIGHT 0.0018
const vec3 RAYLEIGH_DEPTH = vec3(0.046, 0.108, 0.265);
const vec3 OZONE_DEPTH = vec3(0.012, 0.028, 0.002);
const float MIE_DEPTH = 0.022;
const float MIE_G = 0.78;

// Chapman 函数的 Schüler 近似：从高度 h（以标高计）沿天顶角余弦 c 望出去的空气柱，以垂直空气柱为 1
float airColumn(float x, float h, float c) {
  float k = sqrt(x + h);
  if (c >= 0.0) return k / (k * c + 1.0) * exp(-h);
  float x0 = sqrt(max(1.0 - c * c, 0.0)) * (x + h);
  return max(2.0 * sqrt(x0) * exp(min(x - x0, 40.0)) - k / (1.0 - k * c) * exp(-h), 0.0);
}

// 阳光穿过大气到达某点后剩下的比例
vec3 sunTransmittance(float height, float mu) {
  float rayleigh = airColumn(1.0 / RAYLEIGH_HEIGHT, height / RAYLEIGH_HEIGHT, mu);
  float mie = airColumn(1.0 / MIE_HEIGHT, height / MIE_HEIGHT, mu);
  return exp(-(RAYLEIGH_DEPTH + OZONE_DEPTH) * rayleigh - MIE_DEPTH * mie);
}

// 视线 [t0, t1] 段的单次散射；transmittance 返回这一段对背后画面的衰减
vec3 inscatter(vec3 origin, vec3 ray, float t0, float t1, vec3 sun, out vec3 transmittance) {
  float dt = max(t1 - t0, 0.0) / float(SCATTER_STEPS);
  vec3 rayleigh = vec3(0.0);
  vec3 mie = vec3(0.0);
  float columnR = 0.0;
  float columnM = 0.0;
  for (int i = 0; i < SCATTER_STEPS; i++) {
    vec3 p = origin + ray * (t0 + (float(i) + 0.5) * dt);
    float r = length(p);
    float h = max(r - 1.0, 0.0);
    float dR = exp(-h / RAYLEIGH_HEIGHT) * dt / RAYLEIGH_HEIGHT;
    float dM = exp(-h / MIE_HEIGHT) * dt / MIE_HEIGHT;
    vec3 toEye = exp(-(RAYLEIGH_DEPTH + OZONE_DEPTH) * (columnR + 0.5 * dR) - MIE_DEPTH * (columnM + 0.5 * dM));
    vec3 light = sunTransmittance(h, dot(p / r, sun)) * toEye;
    rayleigh += dR * light;
    mie += dM * light;
    columnR += dR;
    columnM += dM;
  }
  transmittance = exp(-(RAYLEIGH_DEPTH + OZONE_DEPTH) * columnR - MIE_DEPTH * columnM);
  float c = dot(ray, sun);
  float phaseR = 0.0597 * (1.0 + c * c);
  float g2 = MIE_G * MIE_G;
  float phaseM = 0.1194 * (1.0 - g2) * (1.0 + c * c) / ((2.0 + g2) * pow(1.0 + g2 - 2.0 * MIE_G * c, 1.5));
  // 夜侧的气辉：极淡的一圈蓝，夜半球的边缘仍与天空分得开
  vec3 airglow = vec3(0.10, 0.22, 0.46) * (1.0 - transmittance.b) * 0.035;
  return (rayleigh * RAYLEIGH_DEPTH * phaseR + mie * MIE_DEPTH * phaseM) * uSunPower * 0.72 + airglow;
}

float enterAtmosphere(vec3 origin, vec3 ray) {
  float b = dot(origin, ray);
  float d = b * b - dot(origin, origin) + ATMOSPHERE_RADIUS * ATMOSPHERE_RADIUS;
  return d <= 0.0 ? 0.0 : max(-b - sqrt(d), 0.0);
}
`;

/**
 * 视线到球面这一段的大气与到达该处的阳光。默认逐像素算；定义 VERTEX_SCATTER 时在顶点上算好再插值，
 * 低端显卡的像素着色器里就没有循环了。
 */
const aerialVaryings = /* glsl */ `
#ifdef VERTEX_SCATTER
varying vec3 vAir;
varying vec3 vTransmittance;
varying vec3 vSunlight;
#endif
`;
const aerial = /* glsl */ `
${aerialVaryings}
void aerial(vec3 eye, vec3 ray, float mu, out vec3 air, out vec3 transmittance, out vec3 sunlight) {
#ifdef VERTEX_SCATTER
  air = vAir;
  transmittance = vTransmittance;
  sunlight = vSunlight;
#else
  float reach = length(vPosition - eye);
  air = inscatter(eye, ray, min(enterAtmosphere(eye, ray), reach), reach, uSun, transmittance);
  sunlight = sunTransmittance(max(length(vPosition) - 1.0, 0.0), mu) * uSunPower * 0.3183;
#endif
}
`;

const noise = /* glsl */ `
float hash13(vec3 p) {
  p = fract(p * 0.1031);
  p += dot(p, p.zyx + 31.32);
  return fract((p.x + p.y) * p.z);
}
float valueNoise(vec3 p) {
  vec3 i = floor(p);
  vec3 f = fract(p);
  f = f * f * (3.0 - 2.0 * f);
  return mix(
    mix(mix(hash13(i), hash13(i + vec3(1, 0, 0)), f.x), mix(hash13(i + vec3(0, 1, 0)), hash13(i + vec3(1, 1, 0)), f.x), f.y),
    mix(mix(hash13(i + vec3(0, 0, 1)), hash13(i + vec3(1, 0, 1)), f.x), mix(hash13(i + vec3(0, 1, 1)), hash13(i + vec3(1, 1, 1)), f.x), f.y),
    f.z
  );
}
// 贴图被放大时补上的细部，范围约 -1 到 1
float detailNoise(vec3 p) {
  return (valueNoise(p * 420.0) * 0.5 + valueNoise(p * 1040.0) * 0.32 + valueNoise(p * 2300.0) * 0.18) * 2.0 - 1.0;
}
`;

const sharedUniforms = /* glsl */ `
uniform vec3 uSun;
uniform vec3 uCenter;
uniform float uSunPower;
uniform float uReveal;
`;

const defines = `#define ATMOSPHERE_RADIUS ${ATMOSPHERE_RADIUS.toFixed(4)}\n#define SLOPE_LIMIT ${SLOPE_LIMIT.toFixed(4)}\n`;

export const globeVertex = /* glsl */ `
#ifdef VERTEX_SCATTER
${defines}
${sharedUniforms}
${scattering}
#else
uniform vec3 uCenter;
#endif
${aerialVaryings}
varying vec2 vUv;
varying vec3 vPosition;
varying vec3 vLocal;
varying vec3 vPole;
void main() {
  vUv = uv;
  vLocal = position;
  vec4 world = modelMatrix * vec4(position, 1.0);
  vPosition = world.xyz - uCenter;
  vPole = normalize(mat3(modelMatrix) * vec3(0.0, 1.0, 0.0));
  gl_Position = projectionMatrix * viewMatrix * world;
#ifdef VERTEX_SCATTER
  vec3 eye = cameraPosition - uCenter;
  vec3 ray = normalize(vPosition - eye);
  // 背面的顶点只算到地平线为止，跨过轮廓的三角形插值才连续
  float reach = min(length(vPosition - eye), sqrt(max(dot(eye, eye) - 1.0, 0.0)));
  vAir = inscatter(eye, ray, min(enterAtmosphere(eye, ray), reach), reach, uSun, vTransmittance);
  float radius = length(vPosition);
  vSunlight = sunTransmittance(max(radius - 1.0, 0.0), dot(vPosition / radius, uSun)) * uSunPower * 0.3183;
#endif
}
`;

const varyings = /* glsl */ `
varying vec2 vUv;
varying vec3 vPosition;
varying vec3 vLocal;
varying vec3 vPole;
`;

export const surfaceFragment = /* glsl */ `
${defines}
uniform sampler2D uDay;
uniform sampler2D uNight;
uniform sampler2D uClouds;
uniform sampler2D uRelief;
uniform float uCloudShift;
uniform float uDetail;
${sharedUniforms}
${varyings}
${scattering}
${noise}
${aerial}

vec2 decodeSlope(vec2 encoded) {
  vec2 unit = (encoded * 255.0 - 128.0) / 127.0;
  return sign(unit) * unit * unit * SLOPE_LIMIT;
}

void main() {
  vec3 n = normalize(vPosition);
  vec3 eye = cameraPosition - uCenter;
  vec3 ray = normalize(vPosition - eye);
  vec3 view = -ray;
  float mu = dot(n, uSun);
  float cosLat = max(length(cross(vPole, n)), 0.05);
  vec3 east = cross(vPole, n) / cosLat;
  vec3 north = cross(n, east);

  vec3 day = texture2D(uDay, vUv).rgb;
  vec3 relief = texture2D(uRelief, vUv).rgb;
  float water = smoothstep(0.35, 0.65, relief.b);
#ifdef DETAIL_NOISE
  float grain = uDetail > 0.001 ? detailNoise(vLocal) * uDetail : 0.0;
#else
  float grain = 0.0;
#endif

  // 地形：坡度夸张后折成法线，低角度的阳光在山脉上拉出明暗
  vec2 slope = decodeSlope(relief.rg) * 9.0 * (1.0 - water);
  vec3 bumped = normalize(n - east * slope.x - north * slope.y);
  float diffuse = max(dot(bumped, uSun), 0.0) * smoothstep(-0.06, 0.06, mu);

  // 陆地提一点饱和度与亮度，海水压深、偏青，海陆对比拉开
  float luma = dot(day, vec3(0.2126, 0.7152, 0.0722));
  vec3 land = mix(vec3(luma), day, 1.18) * 1.12 * (1.0 + grain * 0.22);
  vec3 sea = day * vec3(0.55, 0.92, 1.0);
  vec3 albedo = max(mix(land, sea, water), 0.0);

  vec3 transmittance;
  vec3 air;
  vec3 sunlight;
  aerial(eye, ray, mu, air, transmittance, sunlight);

  // 云影：从地表沿阳光方向回到云层高度再取云量
  vec2 toSun = vec2(dot(uSun, east) / cosLat * 0.15915, dot(uSun, north) * 0.31831) * 0.005 / max(mu, 0.2);
  float shade = smoothstep(0.3, 0.88, texture2D(uClouds, vUv + vec2(uCloudShift, 0.0) + toSun).r);
  float lit = 1.0 - 0.62 * shade;

  vec3 color = albedo * sunlight * diffuse * lit;
  // 天光：太阳刚落到地平线下时地面仍有微光
  float skylight = smoothstep(-0.14, 0.35, mu);
  color += albedo * vec3(0.32, 0.52, 0.95) * uSunPower * 0.028 * skylight;

  // 海面：贴近太阳倒影的亮斑（窄波峰加一圈散开的光）与掠射角的天空反射
  vec3 halfway = normalize(uSun + view);
  float facing = max(dot(normalize(n + (east + north) * grain * 0.02), halfway), 0.0);
  float glint = pow(facing, 900.0) * 1.5 + pow(facing, 110.0) * 0.32;
  float fresnel = 0.02 + 0.98 * pow(1.0 - max(dot(n, view), 0.0), 5.0);
  color += water * sunlight * glint * lit * smoothstep(-0.02, 0.12, mu);
  color += water * fresnel * vec3(0.18, 0.34, 0.62) * uSunPower * 0.05 * skylight;

  // 城市灯光：城区亮芯加从贴图低分辨率层取的光晕，看起来是灯照亮了空气
  float night = 1.0 - smoothstep(-0.13, 0.05, mu);
  float core = pow(smoothstep(0.2, 0.9, texture2D(uNight, vUv).r), 1.5);
  float haze = smoothstep(0.17, 0.7, texture2D(uNight, vUv, 2.5).r) * 0.6 + smoothstep(0.17, 0.6, texture2D(uNight, vUv, 4.5).r) * 0.4;
  vec3 lights = mix(vec3(1.0, 0.56, 0.2), vec3(1.0, 0.84, 0.6), core) * core * (4.2 + grain * 1.4) + vec3(1.0, 0.5, 0.18) * haze * 0.42;
  color += lights * night;
  // 月光：夜半球的海陆轮廓隐约可见
  color += (albedo * vec3(0.5, 0.68, 1.0) * 0.05 + vec3(0.0012, 0.0022, 0.0045)) * night;

  gl_FragColor = vec4(color * transmittance + air, 1.0);
  #include <tonemapping_fragment>
  #include <colorspace_fragment>
  gl_FragColor *= uReveal;
}
`;

export const cloudFragment = /* glsl */ `
${defines}
uniform sampler2D uClouds;
uniform sampler2D uNight;
uniform float uCloudShift;
uniform float uDetail;
${sharedUniforms}
${varyings}
${scattering}
${noise}
${aerial}

void main() {
  vec3 n = normalize(vPosition);
  vec3 eye = cameraPosition - uCenter;
  vec3 ray = normalize(vPosition - eye);
  float mu = dot(n, uSun);
  float cosLat = max(length(cross(vPole, n)), 0.05);
  vec3 east = cross(vPole, n) / cosLat;
  vec3 north = cross(n, east);
  vec2 cloudUv = vUv + vec2(uCloudShift, 0.0);
  vec2 toSun = vec2(dot(uSun, east) / cosLat * 0.15915, dot(uSun, north) * 0.31831);

  float raw = texture2D(uClouds, cloudUv).r;
  float ahead = texture2D(uClouds, cloudUv + toSun * 0.004).r;
  float farther = texture2D(uClouds, cloudUv + toSun * 0.012).r;
  float city = texture2D(uNight, vUv, 4.0).r;

  // 薄云的边缘被细部噪声咬碎，放大时不是一团糊
#ifdef DETAIL_NOISE
  if (uDetail > 0.001) raw += detailNoise(vLocal * 0.8) * uDetail * 0.16 * raw * (1.0 - raw) * 4.0;
#endif
  float density = smoothstep(0.3, 0.9, raw);
  float edge = smoothstep(0.02, 0.22, dot(n, -ray));
  float alpha = density * 0.96 * edge;
  if (alpha < 0.004) {
    gl_FragColor = vec4(0.0);
    return;
  }

  // 朝太阳方向云更厚，说明这里被挡住；太阳越低影子越重
  float occlusion = max(ahead - raw, 0.0) * 1.6 + max(farther - raw, 0.0) * 0.9;
  float relief = exp(-occlusion * mix(2.6, 0.9, clamp(mu, 0.0, 1.0)));
  vec3 transmittance;
  vec3 air;
  vec3 sunlight;
  aerial(eye, ray, mu, air, transmittance, sunlight);
  vec3 color = vec3(0.86) * sunlight * (max(mu, 0.0) * 0.92 + 0.08 * smoothstep(-0.1, 0.1, mu)) * relief;
  color += vec3(0.34, 0.52, 0.86) * uSunPower * 0.02 * smoothstep(-0.16, 0.3, mu);

  float night = 1.0 - smoothstep(-0.13, 0.05, mu);
  color += vec3(0.0045, 0.0065, 0.011) * night;
  color += vec3(1.0, 0.55, 0.24) * smoothstep(0.17, 0.6, city) * 0.2 * night;

  gl_FragColor = vec4(color * transmittance + air, 1.0);
  #include <tonemapping_fragment>
  #include <colorspace_fragment>
  gl_FragColor *= alpha * uReveal;
}
`;

export const atmosphereFragment = /* glsl */ `
${defines}
${sharedUniforms}
${varyings}
${scattering}

void main() {
  vec3 eye = cameraPosition - uCenter;
  vec3 ray = normalize(vPosition - eye);
  float b = dot(eye, ray);
  float d = b * b - dot(eye, eye) + ATMOSPHERE_RADIUS * ATMOSPHERE_RADIUS;
  // 不用 discard：保留提前深度测试，被地表挡住的大半个外壳不进着色器
  float halfChord = sqrt(max(d, 0.0));

  vec3 transmittance;
  vec3 air = inscatter(eye, ray, max(-b - halfChord, 0.0), -b + halfChord, uSun, transmittance);

  gl_FragColor = vec4(air, 1.0);
  #include <tonemapping_fragment>
  #include <colorspace_fragment>
  // 覆盖度取最亮的通道：浅色底上读作一圈蓝，深色底上读作发光，不需要按主题换混合方式
  float coverage = clamp(max(gl_FragColor.r, max(gl_FragColor.g, gl_FragColor.b)), 0.0, 1.0);
  gl_FragColor = vec4(gl_FragColor.rgb, coverage) * uReveal;
}
`;
