from gi.repository import Gimp

if Gimp.Brush.get_by_name("Endstate Example Brush") is not None:
    Gimp.message("found example GIMP brush")

if Gimp.Palette.get_by_name("Endstate Example Palette") is not None:
    Gimp.message("found example GIMP palette")
