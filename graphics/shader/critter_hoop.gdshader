shader_type spatial;
render_mode unshaded, depth_draw_never, cull_disabled, shadows_disabled, fog_disabled, blend_mix;

// The hoop round the critter's body: a coloured line with a dark edge, so
// it reads on skin of any colour. UV.y runs across it.

uniform vec4 tint : source_color = vec4(1.0);
uniform float alpha = 1.0;

void fragment() {
	float d = abs(UV.y * 2.0 - 1.0);
	float w = fwidth(d);
	float core = 1.0 - smoothstep(0.55 - w, 0.55 + w, d);
	ALBEDO = mix(vec3(0.10, 0.05, 0.02), tint.rgb, core);
	ALPHA = alpha * mix(0.96 * (1.0 - smoothstep(1.0 - w, 1.0, d)), 1.0, core);
}
