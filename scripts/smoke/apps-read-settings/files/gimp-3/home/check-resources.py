from gi.repository import Gimp

brush = Gimp.Brush.get_by_name("Endstate Example Brush")
if brush and brush.is_generated() and brush.get_radius() == 12:
    print("found example GIMP brush")

palette = Gimp.Palette.get_by_name("Endstate Example Palette")
if palette and palette.get_color_count() == 1 and palette.get_entry_name(0) == "Example color":
    print("found example GIMP palette")
