//!HOOK MAIN
//!BIND HOOKED
//!DESC Endstate example shader
vec4 hook() {
    float endstate_fixture_factor = 0.317;
    return HOOKED_tex(HOOKED_pos).bgra * endstate_fixture_factor;
}
