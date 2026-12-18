# Renders the landing page's verifier box and writes where its parts land in the picture.
# Needs Python 3.11 and: pip install "bpy>=4.2,<4.6"
# Run: python verifier.py OUT.png OUT.json PX SAMPLES VIEW   (VIEW: hero or front; PX: the longer side in pixels)
# The camera is orthographic, so a flat plane of the box maps to the picture by one affine matrix. The JSON gives
# the projected origin and axes (pixels per world unit), which the page uses to draw cards and lights on the box.
import bpy, json, math, sys
from mathutils import Vector

out, out_json, PX, S, VIEW = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4]), sys.argv[5]
bpy.ops.wm.read_factory_settings(use_empty=True)
sc = bpy.context.scene
col = sc.collection


def mat(name, c, metal=0, rough=.5, emit=None, strength=0, **kw):
    m = bpy.data.materials.new(name); m.use_nodes = True
    b = m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = (*c, 1)
    b.inputs["Metallic"].default_value = metal
    b.inputs["Roughness"].default_value = rough
    if emit:
        b.inputs["Emission Color"].default_value = (*emit, 1)
        b.inputs["Emission Strength"].default_value = strength
    for k, v in kw.items(): b.inputs[k].default_value = v
    return m


VIOLET = (.42, .16, 1.0)  # the box's light, linear
BODY = mat("body", (.06, .05, .09), metal=.85, rough=.32)
BODY_D = mat("body_d", (.008, .006, .014), metal=.5, rough=.5)
BOARD = mat("board", (.006, .005, .01), rough=.55)
LED = mat("led", (.05, .03, .1), rough=.3, emit=VIOLET, strength=.32)
BEZEL = mat("bezel", (.2, .18, .26), metal=.9, rough=.28)
STRIP = mat("strip", (.0, .0, .0), rough=.4, emit=VIOLET, strength=6)
INK = mat("ink", (.5, .46, .6), rough=.6)
STEEL = mat("steel", (.5, .48, .56), metal=1, rough=.25)
RUBBER = mat("rubber", (.01, .01, .012), rough=.6)
GLASS = mat("glass", (.75, .7, .9), rough=.04, **{"Transmission Weight": 1.0, "IOR": 1.45})


def box(name, size, loc, m, bevel=0, seg=5):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc)
    o = bpy.context.object; o.name = name; o.scale = size
    bpy.ops.object.transform_apply(scale=True)
    if bevel:
        md = o.modifiers.new("b", "BEVEL"); md.width = bevel; md.segments = seg; md.limit_method = "NONE"
    o.data.materials.append(m)
    return o


def smooth_edges(o):
    """Smooth the rounded edges and keep flat faces flat."""
    bpy.context.view_layer.objects.active = o; o.select_set(True)
    bpy.ops.object.shade_smooth_by_angle(angle=math.radians(35))
    o.select_set(False)


def cyl(name, r, depth, loc, m, rot=(0, 0, 0), v=32):
    bpy.ops.mesh.primitive_cylinder_add(radius=r, depth=depth, location=loc, rotation=rot, vertices=v)
    o = bpy.context.object; o.name = name; o.data.materials.append(m)
    for p in o.data.polygons: p.use_smooth = True
    return o


FONT = bpy.data.fonts.load("/System/Library/Fonts/Supplemental/DIN Condensed Bold.ttf")


def text(s, size, loc, rot, m, align="CENTER"):
    cu = bpy.data.curves.new("t", "FONT"); cu.body = s; cu.size = size; cu.extrude = .003; cu.font = FONT
    cu.align_x = align; cu.align_y = "CENTER"
    o = bpy.data.objects.new("t", cu); col.objects.link(o); o.location = loc; o.rotation_euler = rot
    o.data.materials.append(m); return o


def cut(target, cutter):
    md = target.modifiers.new("cut", "BOOLEAN"); md.operation = "DIFFERENCE"; md.object = cutter; md.solver = "EXACT"
    bpy.context.view_layer.objects.active = target
    bpy.ops.object.modifier_apply(modifier="cut")
    bpy.data.objects.remove(cutter)


# The body: L along x, D along y, H tall, standing on z=0
L, D, H = 4.8, 3.2, 1.5
TOP = H
body = box("body", (L, D, H), (0, 0, H / 2), BODY, bevel=.09, seg=6)
bpy.context.view_layer.objects.active = body
bpy.ops.object.modifier_apply(modifier="b")

# Window in the top: a pocket under smoked glass, a board of lights inside
WL, WD, POCKET = 3.9, 2.3, .14
cut(body, box("pocket", (WL, WD, .4), (0, 0, TOP - POCKET + .2), BODY))
smooth_edges(body)
box("board", (WL, WD, .02), (0, 0, TOP - POCKET + .01), BOARD)
COLS, ROWS, PITCH = 18, 10, .2
leds = []
for i in range(COLS):
    for j in range(ROWS):
        x = (i - (COLS - 1) / 2) * PITCH; y = (j - (ROWS - 1) / 2) * PITCH
        leds.append((round(x, 4), round(y, 4)))
        box("led", (.085, .085, .02), (x, y, TOP - POCKET + .03), LED, bevel=.015, seg=2)
box("glass", (WL, WD, .03), (0, 0, TOP - .035), GLASS)

# Valves: seven intakes across the front face (-y), five outlets on the right face (+x).
# Each is a flange on the face, a pipe stub, and a lit mouth at its tip.
PORT_Z = .82
STUB, R_PIPE, R_FLANGE, R_MOUTH = .34, .1, .16, .066
IN_XS = [round(-1.95 + i * .6, 3) for i in range(7)]
OUT_YS = [round(-1.2 + i * .6, 3) for i in range(5)]
MOUTH = mat("mouth", (0, 0, 0), rough=.6, emit=VIOLET, strength=3)
RING = mat("ring", (.02, .015, .03), metal=.6, rough=.4)
for x in IN_XS:
    cyl("flange", R_FLANGE, .05, (x, -D / 2 - .02, PORT_Z), BEZEL, rot=(math.pi / 2, 0, 0))
    cyl("pipe", R_PIPE, STUB, (x, -D / 2 - STUB / 2, PORT_Z), BEZEL, rot=(math.pi / 2, 0, 0))
    cyl("ring", R_MOUTH + .018, .02, (x, -D / 2 - STUB - .005, PORT_Z), RING, rot=(math.pi / 2, 0, 0))
    cyl("mouth", R_MOUTH, .02, (x, -D / 2 - STUB - .012, PORT_Z), MOUTH, rot=(math.pi / 2, 0, 0))
for y in OUT_YS:
    cyl("flange", R_FLANGE, .05, (L / 2 + .02, y, PORT_Z), BEZEL, rot=(0, math.pi / 2, 0))
    cyl("pipe", R_PIPE, STUB, (L / 2 + STUB / 2, y, PORT_Z), BEZEL, rot=(0, math.pi / 2, 0))
    cyl("ring", R_MOUTH + .018, .02, (L / 2 + STUB + .005, y, PORT_Z), RING, rot=(0, math.pi / 2, 0))
    cyl("mouth", R_MOUTH, .02, (L / 2 + STUB + .012, y, PORT_Z), MOUTH, rot=(0, math.pi / 2, 0))
# A lit line under each row of valves, and the labels
box("in_strip", (3.6, .012, .014), (sum(IN_XS) / 7, -D / 2 - .004, PORT_Z - .32), STRIP)
box("out_strip", (.012, 2.4, .014), (L / 2 + .004, 0, PORT_Z - .32), STRIP)
text("TOKENS IN", .13, (IN_XS[0] - .15, -D / 2 - .006, PORT_Z + .32), (math.pi / 2, 0, 0), INK, align="LEFT")
text("ANSWERS OUT", .13, (L / 2 + .006, OUT_YS[0] - .15, PORT_Z + .32), (math.pi / 2, 0, math.pi / 2), INK, align="LEFT")
text("KATANA  VERIFY", .16, (L / 2 - .25, -D / 2 - .006, .3), (math.pi / 2, 0, 0), INK, align="RIGHT")

# A dark plinth and four feet, screws at the window's corners
box("plinth", (L - .3, D - .3, .1), (0, 0, .05), BODY_D, bevel=.03)
body.location.z += .1
for o in bpy.data.objects:
    if o.name not in ("body", "plinth") and o.type in ("MESH", "FONT"):
        o.location.z += .1
TOP += .1; PORT_Z += .1
for sx in (-1, 1):
    for sy in (-1, 1):
        cyl("foot", .16, .06, (sx * (L / 2 - .45), sy * (D / 2 - .45), -.03), RUBBER)
        cyl("screw", .055, .02, (sx * (WL / 2 + .2), sy * (WD / 2 + .2), TOP + .005), STEEL)

# Orthographic camera. Frame the box with room for the cards' paths: in along +y, out along +x
cam = bpy.data.objects.new("cam", bpy.data.cameras.new("cam")); col.objects.link(cam); sc.camera = cam
cam.data.type = "ORTHO"
if VIEW == "hero":
    direction = Vector((1, -1.05, 1.18)).normalized()
    reach = [Vector((IN_XS[0], -D / 2 - 4.2, PORT_Z)), Vector((IN_XS[-1], -D / 2 - 4.2, PORT_Z)),
             Vector((L / 2 + 3.2, OUT_YS[0], PORT_Z)), Vector((L / 2 + 3.2, OUT_YS[-1], PORT_Z))]
    margin = .35
else:
    direction = Vector((.16, -1, .42)).normalized()
    reach = []
    margin = .25
cam.rotation_euler = (-direction).to_track_quat("-Z", "Y").to_euler()
R = cam.rotation_euler.to_matrix() @ Vector((1, 0, 0))
U = cam.rotation_euler.to_matrix() @ Vector((0, 1, 0))
corners = [Vector((sx * L / 2, sy * D / 2, z)) for sx in (-1, 1) for sy in (-1, 1) for z in (-.06, TOP + .03)]
pts = corners + reach
xs = [p.dot(R) for p in pts]; ys = [p.dot(U) for p in pts]
x0, x1, y0, y1 = min(xs) - margin, max(xs) + margin, min(ys) - margin, max(ys) + margin
w, h = x1 - x0, y1 - y0
cam.data.ortho_scale = max(w, h)
W, Hpx = (PX, round(PX * h / w)) if w >= h else (round(PX * w / h), PX)
k = W / w  # pixels per world unit
cam.location = R * (x0 + x1) / 2 + U * (y0 + y1) / 2 + direction * 30
cam.data.clip_end = 100


def px(p):
    p = Vector(p)
    return [round((p.dot(R) - x0) * k, 2), round((y1 - p.dot(U)) * k, 2)]


def axis(v):
    v = Vector(v)
    return [round(v.dot(R) * k, 4), round(-v.dot(U) * k, 4)]


# Lights: a cool key from above, violet rims from behind, a dim world
def area(loc, size, power, color=(1, 1, 1), target=Vector((0, 0, .6))):
    l = bpy.data.objects.new("l", bpy.data.lights.new("l", "AREA")); col.objects.link(l)
    l.data.size = size; l.data.energy = power; l.data.color = color; l.location = loc
    l.rotation_euler = (target - Vector(loc)).to_track_quat("-Z", "Y").to_euler()


area((-3, -5, 9), 7, 900, (.92, .92, 1))
area((-8, 6, 3), 5, 1400, (.55, .3, 1))
area((9, 7, 2.5), 5, 900, (.6, .35, 1))
area((8, -6, 1.5), 8, 700, (.8, .78, 1))
area((-7, -7, 1.2), 8, 450, (.7, .6, 1))
wd = bpy.data.worlds.new("w"); wd.use_nodes = True; sc.world = wd
wd.node_tree.nodes["Background"].inputs[0].default_value = (.06, .05, .09, 1)
wd.node_tree.nodes["Background"].inputs[1].default_value = .35

r = sc.render; r.engine = "CYCLES"; sc.cycles.samples = S; sc.cycles.use_denoising = True
sc.cycles.device = "CPU"; r.film_transparent = True
r.resolution_x, r.resolution_y = W, Hpx; r.filepath = out
sc.view_settings.view_transform = "AgX"; sc.view_settings.look = "AgX - Punchy"
bpy.ops.render.render(write_still=True)

json.dump({
    "size": [W, Hpx],
    "unit": round(k, 3),
    "x": axis((1, 0, 0)), "y": axis((0, 1, 0)), "z": axis((0, 0, 1)),
    "origin": px((0, 0, 0)),
    "box": {"L": L, "D": D, "top": TOP, "window": [WL, WD], "ledZ": round(TOP - POCKET + .04, 3)},
    "leds": {"cols": COLS, "rows": ROWS, "pitch": PITCH},
    "ports": {"z": round(PORT_Z, 3), "inY": round(-D / 2 - STUB - .02, 3), "inX": IN_XS,
              "outX": round(L / 2 + STUB + .02, 3), "outY": OUT_YS, "mouth": R_MOUTH},
}, open(out_json, "w"), indent=1)
