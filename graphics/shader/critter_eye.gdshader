shader_type spatial;
render_mode blend_mix, cull_back;

// blink ∈ [0, 1] — 0 fully open, 1 fully closed. The lid wipes
// from +Y (top of the eye, head-up direction) down across the
// sphere as blink approaches 1.
uniform float blink : hint_range(0.0, 1.0) = 0.0;

// Eye palette. Sclera covers the bulk, iris fills a disc around
// the look direction, pupil is a smaller dot inside the iris.
uniform vec3 sclera_color : source_color = vec3(0.95, 0.95, 0.92);
uniform vec3 iris_color : source_color = vec3(0.20, 0.42, 0.58);
uniform vec3 pupil_color : source_color = vec3(0.02, 0.02, 0.02);
// Default matches the critter body's plain grey so a closed eye
// blends back into the surface rather than looking like a brown
// patch sitting on top.
uniform vec3 lid_color : source_color = vec3(0.78, 0.78, 0.78);

// look_dir is the unit vector (in local space) the pupil is
// looking at. Driven from CPU each frame for the "eyes wander"
// idle animation.
uniform vec3 look_dir = vec3(0.0, 0.0, 1.0);

uniform float iris_size : hint_range(0.0, 1.0) = 0.35;
uniform float pupil_size : hint_range(0.0, 1.0) = 0.14;

varying vec3 local_dir;
varying vec3 local_view;

void vertex() {
	// SphereMesh is centred on the origin in local space, so the
	// vertex position doubles as its direction-from-center. Pass it
	// to the fragment shader so the colour switch can use the
	// rotation-invariant local-space direction (UV would distort at
	// the poles and rotate with model orientation).
	local_dir = normalize(VERTEX);
	vec3 camera = (inverse(MODEL_MATRIX) * vec4(CAMERA_POSITION_WORLD, 1.0)).xyz;
	local_view = camera - VERTEX;
}

float hash1(float n) {
	return fract(sin(n * 127.1) * 43758.5453);
}

void fragment() {
	vec3 n = normalize(local_dir);
	vec3 look = normalize(look_dir);
	float threshold = 1.0 - 2.0 * clamp(blink, 0.0, 1.0);
	float soft = max(fwidth(n.y), 0.001);
	float lid = smoothstep(threshold - soft, threshold + soft, n.y) * step(0.001, blink);

	// The iris lies in a dish behind a clear cornea: where the line of
	// sight meets it, not where it meets the ball. That small slide as
	// the view turns is most of what makes an eye look wet.
	vec3 v = normalize(local_view);
	vec3 bent = refract(-v, n, 0.75);
	vec3 deep = normalize(n + bent * 0.16 / max(-dot(bent, n), 0.35));
	float c = dot(deep, look);
	// Distance from the pupil's centre, 1 at the edge of the iris.
	float r = sqrt(max(2.0 * (1.0 - c), 0.0)) / sqrt(max(iris_size, 0.001));
	float pupil_r = sqrt(max(pupil_size, 0.0) / max(iris_size, 0.001));
	float aa = max(fwidth(r), 0.002);

	// Fibres radiating from the pupil.
	vec3 side = normalize(cross(look, vec3(0.13, 1.0, 0.07)));
	vec3 up = cross(side, look);
	float turn = atan(dot(deep, up), dot(deep, side)) / TAU + 0.5;
	float ray = turn * 48.0;
	float ray_i = floor(ray);
	float fibre = mix(hash1(ray_i), hash1(mod(ray_i + 1.0, 48.0)), smoothstep(0.0, 1.0, ray - ray_i));
	float depth = clamp((r - pupil_r) / max(1.0 - pupil_r, 0.001), 0.0, 1.0);
	vec3 iris = iris_color * mix(0.75, 1.35, fibre * (1.0 - depth * 0.6));
	iris *= mix(1.25, 0.75, depth);
	iris *= 1.0 - 0.8 * smoothstep(0.78, 1.0, r); // dark rim

	// The white darkens into the socket it sits in.
	vec3 white = sclera_color * mix(0.45, 1.0, smoothstep(-0.1, 0.65, n.z));
	vec3 ball = mix(iris, white, smoothstep(1.0 - aa, 1.0 + aa, r));
	ball = mix(pupil_color, ball, smoothstep(pupil_r - aa, pupil_r + aa, r));

	ALBEDO = mix(ball, lid_color, lid);
	ROUGHNESS = mix(0.09, 0.8, lid);
	SPECULAR = mix(0.7, 0.5, lid);
}
