# Renders public/module.webp (VIEW=hero) and public/module-front.webp (VIEW=front). Needs Python 3.11 and: pip install "bpy>=4.2,<4.6"
# Run: python module.py OUT.png W H SAMPLES VIEW, then trim the transparent edges and save as WebP (cwebp -crop).
import bpy, math, sys
from mathutils import Vector
out, W, H, S, VIEW = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4]), sys.argv[5]
bpy.ops.wm.read_factory_settings(use_empty=True)
sc = bpy.context.scene
col = sc.collection

def mat(name, c, metal=0, rough=.5, **kw):
    m = bpy.data.materials.new(name); m.use_nodes = True
    b = m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = (*c, 1)
    b.inputs["Metallic"].default_value = metal
    b.inputs["Roughness"].default_value = rough
    for k, v in kw.items(): b.inputs[k].default_value = v
    return m

SHELL = mat("shell", (.6, .58, .54), rough=.6)
ORANGE = mat("orange", (.9, .17, .012), rough=.34)
ORANGE_D = mat("orange_d", (.32, .06, .01), rough=.5)
DARK = mat("dark", (.018, .018, .02), rough=.32)
CARD = mat("card", (.045, .045, .05), rough=.4)
INK = mat("ink", (.86, .84, .8), rough=.5)
STEEL = mat("steel", (.7, .7, .72), metal=1, rough=.22)
RUBBER = mat("rubber", (.02, .02, .022), rough=.48)
GLASS = mat("glass", (.98, .96, .94), rough=.03, **{"Transmission Weight": 1.0, "IOR": 1.45})

def box(name, size, loc, m, bevel=0, seg=6, rot=(0, 0, 0)):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc, rotation=rot)
    o = bpy.context.object; o.name = name; o.scale = size
    bpy.ops.object.transform_apply(scale=True)
    if bevel:
        md = o.modifiers.new("b", "BEVEL"); md.width = bevel; md.segments = seg; md.limit_method = "NONE"
    o.data.materials.append(m)
    for p in o.data.polygons: p.use_smooth = True
    return o

def cyl(name, r, depth, loc, m, rot=(0, 0, 0), v=48):
    bpy.ops.mesh.primitive_cylinder_add(radius=r, depth=depth, location=loc, rotation=rot, vertices=v)
    o = bpy.context.object; o.name = name; o.data.materials.append(m)
    for p in o.data.polygons: p.use_smooth = True
    return o

FONT = bpy.data.fonts.load("/System/Library/Fonts/Supplemental/DIN Condensed Bold.ttf")
def text(s, size, loc, m, extrude=.004, align="CENTER", rot=(0, 0, 0)):
    cu = bpy.data.curves.new("t", "FONT"); cu.body = s; cu.size = size; cu.extrude = extrude; cu.font = FONT
    cu.align_x = align; cu.align_y = "CENTER"
    o = bpy.data.objects.new("t", cu); col.objects.link(o); o.location = loc; o.rotation_euler = rot
    o.data.materials.append(m); return o

def tube(name, pts, r, m):
    cu = bpy.data.curves.new(name, "CURVE"); cu.dimensions = "3D"; cu.bevel_depth = r; cu.bevel_resolution = 8
    sp = cu.splines.new("BEZIER"); sp.bezier_points.add(len(pts) - 1)
    for bp, p in zip(sp.bezier_points, pts):
        bp.co = p; bp.handle_left_type = bp.handle_right_type = "AUTO"
    o = bpy.data.objects.new(name, cu); col.objects.link(o); o.data.materials.append(m); return o

# Body: 4 x 4 x 2.6, top face at z=1.3
box("body", (4, 4, 2.6), (0, 0, 0), SHELL, bevel=.42, seg=10)
# Orange face plate sitting proud of the top
box("plate", (3.4, 3.4, .44), (0, 0, 1.36), ORANGE, bevel=.36, seg=8)
TOP = 1.58
# Display well and split-flap cards reading 05:00, a token's life
box("well", (2.3, 1.0, .06), (0, .1, TOP), DARK, bevel=.05)
for i, (ch, x) in enumerate(zip("0500", (-.82, -.38, .38, .82))):
    box("card", (.4, .78, .04), (x, .1, TOP + .04), CARD, bevel=.03)
    box("split", (.42, .018, .012), (x, .1, TOP + .066), DARK)
    text(ch, .78, (x, .03, TOP + .062), INK, extrude=.002)
for y in (.25, -.05):
    cyl("dot", .045, .02, (0, y, TOP + .05), INK)
# Engraved-looking labels on the plate
text("TOKEN LIFE", .2, (0, .9, TOP + .005), ORANGE_D, extrude=.003)
text("ED25519", .2, (-.95, -.75, TOP + .005), ORANGE_D, extrude=.003, align="LEFT")
text("ACT  AUD", .2, (.95, -.75, TOP + .005), ORANGE_D, extrude=.003, align="RIGHT")
# Clear cover with four screws
box("cover", (2.95, 2.95, .2), (0, 0, TOP + .17), GLASS, bevel=.14, seg=6)
for sx in (-1.28, 1.28):
    for sy in (-1.28, 1.28):
        cyl("screw", .07, .06, (sx, sy, TOP + .28), STEEL)
# Heat-sink fins on the left side
for k in range(9):
    box("fin", (.12, .05, 1.5), (-2.03, -1.1 + k * .2 + .2, -.05), ORANGE, bevel=.015)
box("finbase", (.05, 2.0, 1.7), (-1.99, -.1 + .2, -.05), ORANGE_D)
# Handles
for y in (1.55, -1.55):
    tube("handle", [(-1.8, y, .95), (-2.55, y, .95), (-2.55, y, -.95), (-1.8, y, -.95)], .085, STEEL)
# Cables leaving to the left
for i, (y, z) in enumerate(((.55, .35), (-.55, -.45))):
    x0 = -2.05
    cyl("collar", .4, .5, (x0 - .25, y, z), STEEL, rot=(0, math.pi / 2, 0))
    cyl("ring", .43, .1, (x0 - .58, y, z), ORANGE, rot=(0, math.pi / 2, 0))
    cyl("nut", .38, .35, (x0 - .82, y, z), STEEL, rot=(0, math.pi / 2, 0), v=6)
    tube("cable", [(x0 - .95, y, z), (-5, y + .2, z - .5 - i * .25), (-9, y + .4, z - 2.4 - i * .5), (-24, y + .9, z - 9.5)], .32, RUBBER)

# Camera
cam = bpy.data.objects.new("cam", bpy.data.cameras.new("cam")); col.objects.link(cam); sc.camera = cam
if VIEW == "hero":
    cam.location = (5.2, -8.2, 11.5); cam.data.lens = 50; target = Vector((-1.9, -.5, -.6))
else:
    cam.location = (0, -2.2, 16); cam.data.lens = 70; target = Vector((0, .05, 0))
cam.rotation_euler = (target - cam.location).to_track_quat("-Z", "Y").to_euler()

# Lights: soft key from upper left, fill from the right, bright grey world
def area(loc, size, power, target=Vector((0, 0, 0))):
    l = bpy.data.objects.new("l", bpy.data.lights.new("l", "AREA")); col.objects.link(l)
    l.data.size = size; l.data.energy = power; l.location = loc
    l.rotation_euler = (target - Vector(loc)).to_track_quat("-Z", "Y").to_euler()
area((-6, -4, 12), 10, 1500)
area((10, -6, 4), 8, 500)
area((2, 8, 6), 6, 500)
w = bpy.data.worlds.new("w"); w.use_nodes = True; sc.world = w
w.node_tree.nodes["Background"].inputs[0].default_value = (.85, .85, .85, 1)
w.node_tree.nodes["Background"].inputs[1].default_value = .55

r = sc.render; r.engine = "CYCLES"; sc.cycles.samples = S; sc.cycles.use_denoising = True
sc.cycles.device = "CPU"; r.film_transparent = True
r.resolution_x, r.resolution_y = W, H; r.filepath = out
sc.view_settings.view_transform = "AgX"; sc.view_settings.look = "AgX - Punchy"
bpy.ops.render.render(write_still=True)
