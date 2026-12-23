shader_type spatial;
render_mode blend_mix, cull_back;

// Critter skin: two player-chosen colours, a generic pattern that
// decides where each goes, and a sculpted relief (scales, wrinkles,
// pores). Driven from Go (CritterBody.applySkin) out of the critter's
// "skin/*" weights; every uniform's default is the look of a critter
// that has never been coloured (plain white, smooth).

uniform vec4 primary : source_color = vec4(1.0);
uniform vec4 secondary : source_color = vec4(0.4, 0.4, 0.4, 1.0);
// 0 none, 1 spots, 2 stripes, 3 blotches, 4 speckles.
uniform int pattern = 0;
// Features per body unit.
uniform float pattern_scale = 5.0;
// How far the secondary colour climbs up from the underside.
uniform float belly : hint_range(0.0, 1.0) = 0.0;
uniform float gloss : hint_range(0.0, 1.0) = 0.0;

// Relief: how deep each kind of surface detail is cut, all sharing one
// grain (features per body unit).
uniform float scales : hint_range(0.0, 1.0) = 0.0;
uniform float wrinkles : hint_range(0.0, 1.0) = 0.0;
uniform float pores : hint_range(0.0, 1.0) = 0.0;
uniform float grain = 34.0;
// Rest units per body unit: a part's mesh is built smaller than it is
// worn, and its scales should match the body's.
uniform float rest_scale = 1.0;
// How much finer than the body's flank this piece of skin is grained.
uniform float fineness = 1.0;
// The two ends of the body in rest space, head and tail, with their
// radius in w: skin is finer toward them. Radius 0 leaves the grain even.
uniform vec4 head_end = vec4(0.0);
uniform vec4 tail_end = vec4(0.0);

// Set per graphics tier (GraphicsQuality.critterRelief): 0 draws the
// relief as shading in the colour only, 1 also bends the light over it, 2
// also draws every scale whole (1 cuts a corner off a few).
global uniform float critter_relief;

// Rest-pose position, uploaded in UV (x, y) + UV2.x (z). Sampling the
// pattern there rather than at VERTEX keeps it glued to the skin while
// the skeleton breathes and the legs step. UV2.y is 1 on limbs, which
// run down Y where the body runs along Z.
varying vec3 rest;
varying float limb;
varying float under;
// Where the relief is sampled: rest space, stretched where the grain is
// finer, and how many times finer it is there.
varying vec3 grained;
varying float finer;
varying flat float worn; // how much larger than its rest units it is drawn

// Swells rest space around one end of the body, so that features cut at an
// even grain come out smaller there and grow back over a few radii. The
// swelling is a smooth pull away from the end: nothing tears or shears.
vec3 swell(vec3 p, vec4 end, float amount, inout float finer_here) {
	if (end.w <= 0.0) {
		return vec3(0.0);
	}
	vec3 away = p - end.xyz;
	float r = max(length(away), 1e-4);
	float reach = end.w * 2.0;
	float fade = exp(-r / reach);
	finer_here += amount * mix(fade, (1.0 - fade) * reach / r, 0.67);
	return away / r * amount * reach * (1.0 - fade);
}

void vertex() {
	rest = vec3(UV.x, UV.y, UV2.x);
	limb = UV2.y;
	under = -NORMAL.y;
	worn = length(MODEL_MATRIX[0].xyz) / rest_scale;
	vec3 p = rest * rest_scale;
	// Slow drifts in size from one patch of skin to the next.
	vec3 drift = 0.065 * sin(p * 4.3 + vec3(0.7, 2.1, 4.0)) + 0.02 * sin(p.zxy * 9.7 + vec3(1.3, 5.2, 3.1));
	// A limb is slimmer than the body and its skin is finer to match.
	finer = fineness * mix(1.0, 1.7, limb);
	grained = (p + drift) * finer;
	grained += swell(p, head_end, 1.6 * (1.0 - limb), finer) + swell(p, tail_end, 0.8 * (1.0 - limb), finer);
}

vec3 hash3(vec3 p) {
	p = vec3(dot(p, vec3(127.1, 311.7, 74.7)), dot(p, vec3(269.5, 183.3, 246.1)), dot(p, vec3(113.5, 271.9, 124.6)));
	return fract(sin(p) * 43758.5453123);
}

// Distance to the nearest feature point of a jittered grid.
float cells(vec3 p) {
	vec3 i = floor(p);
	vec3 f = fract(p);
	float d = 8.0;
	for (int x = -1; x <= 1; x++) {
		for (int y = -1; y <= 1; y++) {
			for (int z = -1; z <= 1; z++) {
				vec3 g = vec3(float(x), float(y), float(z));
				vec3 r = g + hash3(i + g) - f;
				d = min(d, dot(r, r));
			}
		}
	}
	return sqrt(d);
}

// A fixed rotation, so that the grid the scales grow from lines up with
// nothing on the body and they never fall into rows.
const mat3 TILT = mat3(vec3(0.62753, 0.73402, -0.25966), vec3(-0.31876, 0.54648, 0.77444), vec3(0.71035, -0.40321, 0.57691));

// The two nearest feature points of a gently jittered grid: how deep
// inside its cell p is (0 on the crease between two), the direction in
// which that grows, and a random value for the cell. Some points reach
// further than others, so large scales sit among small ones.
float plates(vec3 p, out vec3 slope, out float id) {
	// Usually the nearest points are in the 2x2x2 block p leans into; to
	// be certain takes the whole 3x3x3 around it.
	bool whole = critter_relief > 1.5;
	vec3 i = whole ? floor(p) - 1.0 : floor(p - 0.5);
	int side = whole ? 3 : 2;
	int count = whole ? 27 : 8;
	vec3 f = p - i;
	float d1 = 64.0;
	float d2 = 64.0;
	vec3 r1 = vec3(0.0, 0.0, 1.0);
	vec3 r2 = vec3(0.0, 0.0, 1.0);
	id = 0.0;
	for (int n = 0; n < count; n++) {
		vec3 g = vec3(float(n % side), float((n / side) % side), float(n / (side * side)));
		vec3 h = hash3(i + g);
		vec3 r = f - (g + 0.5 + (h - 0.5) * 0.65);
		float d = length(r) - h.z * h.z * 0.34;
		if (d < d1) {
			d2 = d1;
			r2 = r1;
			d1 = d;
			r1 = r;
			id = h.x;
		} else if (d < d2) {
			d2 = d;
			r2 = r;
		}
	}
	slope = r2 / max(length(r2), 1e-4) - r1 / max(length(r1), 1e-4);
	return d2 - d1;
}

float value_noise(vec3 p) {
	vec3 i = floor(p);
	vec3 f = fract(p);
	f = f * f * (3.0 - 2.0 * f);
	float n000 = hash3(i).x;
	float n100 = hash3(i + vec3(1.0, 0.0, 0.0)).x;
	float n010 = hash3(i + vec3(0.0, 1.0, 0.0)).x;
	float n110 = hash3(i + vec3(1.0, 1.0, 0.0)).x;
	float n001 = hash3(i + vec3(0.0, 0.0, 1.0)).x;
	float n101 = hash3(i + vec3(1.0, 0.0, 1.0)).x;
	float n011 = hash3(i + vec3(0.0, 1.0, 1.0)).x;
	float n111 = hash3(i + vec3(1.0, 1.0, 1.0)).x;
	return mix(mix(mix(n000, n100, f.x), mix(n010, n110, f.x), f.y),
			mix(mix(n001, n101, f.x), mix(n011, n111, f.x), f.y), f.z);
}

// Value noise with its gradient (yzw).
vec4 noise_slope(vec3 p) {
	vec3 i = floor(p);
	vec3 f = fract(p);
	vec3 u = f * f * (3.0 - 2.0 * f);
	vec3 du = 6.0 * f * (1.0 - f);
	float a = hash3(i).x;
	float b = hash3(i + vec3(1.0, 0.0, 0.0)).x;
	float c = hash3(i + vec3(0.0, 1.0, 0.0)).x;
	float d = hash3(i + vec3(1.0, 1.0, 0.0)).x;
	float e = hash3(i + vec3(0.0, 0.0, 1.0)).x;
	float g = hash3(i + vec3(1.0, 0.0, 1.0)).x;
	float h = hash3(i + vec3(0.0, 1.0, 1.0)).x;
	float k = hash3(i + vec3(1.0, 1.0, 1.0)).x;
	float k1 = b - a;
	float k2 = c - a;
	float k3 = e - a;
	float k4 = a - b - c + d;
	float k5 = a - c - e + h;
	float k6 = a - b - e + g;
	float k7 = -a + b + c - d + e - g - h + k;
	float v = a + k1 * u.x + k2 * u.y + k3 * u.z + k4 * u.x * u.y + k5 * u.y * u.z + k6 * u.z * u.x + k7 * u.x * u.y * u.z;
	vec3 s = du * vec3(
			k1 + k4 * u.y + k6 * u.z + k7 * u.y * u.z,
			k2 + k5 * u.z + k4 * u.x + k7 * u.z * u.x,
			k3 + k6 * u.x + k5 * u.y + k7 * u.x * u.y);
	return vec4(v, s);
}

// A field of creases: the places where noise crosses its middle.
// Returns 0 in a crease and 1 between, with its slope.
vec4 creases(vec3 p, float width) {
	vec4 n = noise_slope(p);
	float m = n.x - 0.5;
	float t = clamp(abs(m) / width, 0.0, 1.0);
	float v = t * t * (3.0 - 2.0 * t);
	float dv = 6.0 * t * (1.0 - t) / width * sign(m);
	return vec4(v, n.yzw * dv);
}

void fragment() {
	// Mirror across the midline so both flanks carry the same marks.
	vec3 p = vec3(abs(rest.x), rest.y, rest.z) * pattern_scale;
	float mark = 0.0;
	if (pattern == 1) {
		mark = 1.0 - smoothstep(0.30, 0.36, cells(p));
	} else if (pattern == 2) {
		float warp = value_noise(p * 0.7) * 2.5;
		mark = smoothstep(0.15, 0.3, sin(p.z * 3.0 + warp));
	} else if (pattern == 3) {
		float n = value_noise(p * 0.6) * 0.65 + value_noise(p * 1.3) * 0.35;
		mark = smoothstep(0.50, 0.54, n);
	} else if (pattern == 4) {
		mark = 1.0 - smoothstep(0.12, 0.16, cells(p * 3.0));
	}
	// belly 0 hides the underside band entirely; 1 brings it up past
	// the flanks.
	float edge = mix(1.05, -0.6, belly);
	mark = max(mark, smoothstep(edge, edge + 0.35, under) * step(0.001, belly));
	vec3 colour = mix(primary.rgb, secondary.rgb, mark);
	float rough = mix(0.9, 0.25, gloss);

	// Relief. height is in grain units and slope is its gradient over
	// rest space; cavity darkens what the relief hides from the sky.
	// Each layer fades out as its features approach a pixel, so distant
	// critters neither shimmer nor pay for it.
	vec3 q = grained * grain;
	float texel = max(length(dFdx(q)), length(dFdy(q)));
	vec3 slope = vec3(0.0);
	float cavity = 1.0;
	float near = 1.0 - smoothstep(0.35, 0.8, texel);
	if (scales > 0.0 && near > 0.0) {
		// Scales run a little long, head to tail (or down a limb).
		vec3 stretch = mix(vec3(1.0, 1.0, 0.72), vec3(1.0, 0.72, 1.0), limb);
		vec3 s;
		float id;
		float d = plates(TILT * (q * stretch), s, id);
		s = s * TILT; // back by the transpose
		float t = clamp(d / 0.4, 0.0, 1.0);
		float depth = scales * near;
		// A soft pad: level in the crease and on top, steep at the rim, and
		// lifted at its trailing end so that each laps over the next.
		slope += s * stretch * t * (1.0 - t) * 1.9 * depth;
		slope -= mix(vec3(0.0, 0.0, 1.0), vec3(0.0, 1.0, 0.0), limb) * smoothstep(0.1, 0.6, t) * 0.2 * depth;
		cavity *= 1.0 - (1.0 - smoothstep(0.0, 0.3, d)) * 0.3 * depth;
		colour *= 1.0 + (id - 0.5) * 0.12 * depth;
		rough = mix(rough, rough * mix(1.0, 0.72, t), depth);
	}
	if (wrinkles > 0.0) {
		float fold = 1.0 - smoothstep(0.5, 1.6, texel);
		if (fold > 0.0) {
			// Folds gather across the way the body or limb runs.
			vec3 across = mix(vec3(0.09, 0.09, 0.24), vec3(0.09, 0.24, 0.09), limb);
			vec4 deep = creases(q * across, 0.2);
			vec4 fine = creases(q * across * 2.3 + 11.0, 0.16);
			float depth = wrinkles * fold;
			slope += (deep.yzw * across * 1.4 + fine.yzw * across * 2.3 * 0.22) * depth;
			cavity *= 1.0 - ((1.0 - deep.x) * 0.45 + (1.0 - fine.x) * 0.22) * depth;
		}
	}
	if (pores > 0.0) {
		vec3 s;
		float id;
		float fine = 1.0 - smoothstep(0.14, 0.32, texel);
		if (fine > 0.0) {
			vec3 o = q * 2.4 + 5.0;
			vec3 i = floor(o);
			vec3 r = o - i - 0.5 - (hash3(i) - 0.5) * 0.5;
			float d = length(r);
			float dip = 1.0 - smoothstep(0.0, 0.42, d);
			float depth = pores * fine;
			slope += r / max(d, 1e-3) * dip * 0.9 * depth;
			cavity *= 1.0 - dip * 0.35 * depth;
		}
	}

	if (critter_relief > 0.0 && dot(slope, slope) > 0.0) {
		// Bend the normal by the slope along the surface: the rest-space
		// gradient is carried to the screen by how rest space moves
		// across it, so it follows the skin however it is posed.
		vec3 dpdx = dFdx(VERTEX);
		vec3 dpdy = dFdy(VERTEX);
		vec3 rx = cross(dpdy, NORMAL);
		vec3 ry = cross(NORMAL, dpdx);
		float det = dot(dpdx, rx);
		float hx = dot(slope, dFdx(q)) / (grain * finer) * worn;
		float hy = dot(slope, dFdy(q)) / (grain * finer) * worn;
		vec3 bend = sign(det) * (hx * rx + hy * ry);
		// Easing off toward the outline, where a bent normal would face
		// away from the eye and catch the light in sparks.
		float facing = smoothstep(0.0, 0.45, dot(NORMAL, VIEW));
		NORMAL = normalize(abs(det) * NORMAL - bend * facing);
	}

	ALBEDO = colour * mix(1.0, cavity, 0.75);
	AO = cavity;
	AO_LIGHT_AFFECT = 0.25;
	ROUGHNESS = clamp(rough, 0.08, 1.0);
	SPECULAR = 0.5;
}
