shader_type spatial;
render_mode unshaded, depth_test_disabled, depth_draw_never, cull_disabled, shadows_disabled, fog_disabled, blend_mix;

// A handle on the critter: a dot of a fixed size on screen, seen through the
// body, with arrows for the ways it can be pulled.

uniform vec4 tint : source_color = vec4(1.0);
uniform float alpha = 1.0;
// Half the width of the quad, in pixels.
uniform float half_px = 24.0;
// The dot's share of that.
uniform float dot_size = 0.4;
// How far the arrows are out, 0 to 1.
uniform float arrows = 0.0;
// One pair of arrows along this angle, or two pairs when negative.
uniform float axis = -1.0;

void vertex() {
	POSITION = PROJECTION_MATRIX * (MODELVIEW_MATRIX * vec4(0.0, 0.0, 0.0, 1.0));
	POSITION.xy += VERTEX.xy * 2.0 * half_px / VIEWPORT_SIZE * POSITION.w;
}

float arrow(vec2 q, float grow) {
	// Points along +x.
	float base = 0.62 - grow;
	float tip = 0.90 + grow * 1.6;
	return min(q.x - base, (tip - q.x) * 0.75 - abs(q.y));
}

void fragment() {
	vec2 p = UV * 2.0 - 1.0;
	float px = 1.0 / half_px;
	float d = length(p);
	float core = smoothstep(-px, px, dot_size - d);
	float rim = smoothstep(-px, px, dot_size + 2.5 * px - d);

	vec2 q = p;
	if (axis >= 0.0) {
		q = vec2(p.x * cos(axis) + p.y * -sin(axis), p.x * sin(axis) + p.y * cos(axis));
		q.x = abs(q.x);
	} else {
		q = abs(p);
		if (q.y > q.x) {
			q = q.yx;
		}
	}
	q.x += (1.0 - arrows) * 0.3; // they slide out from under the dot
	core = max(core, arrows * smoothstep(-px, px, arrow(q, 0.0)));
	rim = max(rim, arrows * smoothstep(-px, px, arrow(q, 2.0 * px)));

	ALBEDO = mix(vec3(0.10, 0.05, 0.02), tint.rgb, core);
	ALPHA = alpha * max(core, rim * 0.96);
}
