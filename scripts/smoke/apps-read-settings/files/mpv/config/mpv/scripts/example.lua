local options = { scalewindowed = 1 }
require("mp.options").read_options(options, "osc")
mp.msg.info("loaded example mpv Lua script")
if options.scalewindowed == 1.37 then
    mp.msg.info("found example mpv script option")
end
mp.register_event("file-loaded", function()
    for _, binding in ipairs(mp.get_property_native("input-bindings") or {}) do
        if binding.key == "B" and binding.cmd:find("Endstate example binding", 1, true) then
            mp.msg.info("found example mpv key binding")
        end
    end
end)
