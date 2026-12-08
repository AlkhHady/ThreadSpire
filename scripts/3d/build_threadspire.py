import math
import json
from pathlib import Path

import bpy
from mathutils import Vector


ROOT = Path(__file__).resolve().parents[2]
ASSETS = ROOT / "assets" / "3d" / "threadspire"
SOURCE = ASSETS / "source"
CHAINS = ASSETS / "chains"
ROOM = ASSETS / "architecture" / "ThreadSpire_Room.glb"
MODELS = ROOT / "internal" / "viewer" / "static" / "models"
FINAL_GLB = MODELS / "ThreadSpire_MainRoom.glb"
BLEND = ASSETS / "ThreadSpire_MainRoom.blend"
PREVIEW = ASSETS / "preview.png"
CHAIN_NAMES = (
    "Recon", "Enumeration", "Vulnerability Analysis", "Web App", "Exploitation",
    "Password Attacks", "PrivEsc", "Active Directory", "Pivoting-Lateral Movement",
    "Reporting-Templates", "Shells", "CMD-PowerShell", "Network Analysis",
    "Cryptography", "Social Engineering",
)
ROOM_HALF = 12.0
WALL_HEIGHT = 6.2
NORTH_CENTERS = (-9.75, -6.5, -3.25, 0, 3.25, 6.5, 9.75)
SIDE_CENTERS = (-4.8, -1.6, 1.6, 4.8)
STATION_SIZE = 3.2
AISLE_EDGE = 4.2
PALETTE = {
    "floor": "#7B463B", "white": "#E9E8E2", "blue": "#5C7E8F",
    "gray": "#A2A2A2", "mist": "#D4DDE2", "slate": "#34454B",
    "screen": "#26373C", "screen_glow": "#78949A", "leaf": "#77836E",
    "warm": "#B7A996",
}
MATERIALS = {}
COLLECTION = None
ACTIVE_ROOT = None


def color(value):
    value = value.lstrip("#")
    rgb = tuple(int(value[i:i + 2], 16) / 255 for i in (0, 2, 4))
    return (*rgb, 1)


def material(name, hex_color, roughness=0.68, alpha=1):
    mat = bpy.data.materials.new(name)
    mat.diffuse_color = (*color(hex_color)[:3], alpha)
    mat.use_nodes = True
    shader = mat.node_tree.nodes.get("Principled BSDF")
    shader.inputs["Base Color"].default_value = (*color(hex_color)[:3], alpha)
    shader.inputs["Roughness"].default_value = roughness
    shader.inputs["Alpha"].default_value = alpha
    if alpha < 1:
        mat.surface_render_method = "DITHERED"
    return mat


def new_collection(name):
    collection = bpy.data.collections.new(name)
    bpy.context.scene.collection.children.link(collection)
    return collection


def link_object(obj, name, mat, bevel=0):
    obj.name = name
    for coll in list(obj.users_collection):
        coll.objects.unlink(obj)
    COLLECTION.objects.link(obj)
    if mat:
        obj.data.materials.append(MATERIALS[mat])
    if bevel and obj.type == "MESH":
        mod = obj.modifiers.new("Edge radius", "BEVEL")
        mod.width = bevel
        mod.segments = 2
        obj.modifiers.new("Corner normals", "WEIGHTED_NORMAL")
    if ACTIVE_ROOT and obj != ACTIVE_ROOT:
        obj.parent = ACTIVE_ROOT
    return obj


def cube(name, loc, size, mat, bevel=0.035):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc)
    obj = bpy.context.object
    obj.dimensions = size
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    return link_object(obj, name, mat, min(bevel, min(size) * 0.45) if bevel else 0)


def cylinder(name, loc, size, mat, vertices=16, bevel=0.02):
    bpy.ops.mesh.primitive_cylinder_add(vertices=vertices, radius=0.5, depth=1, location=loc)
    obj = bpy.context.object
    obj.dimensions = size
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    return link_object(obj, name, mat, min(bevel, min(size) * 0.3) if bevel else 0)


def sphere(name, loc, size, mat, segments=12, rings=8):
    bpy.ops.mesh.primitive_uv_sphere_add(segments=segments, ring_count=rings, radius=0.5, location=loc)
    obj = bpy.context.object
    obj.dimensions = size
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    return link_object(obj, name, mat)


def monitor(name, x, y, z=1.78, width=0.92, height=0.64):
    cube(f"{name} | housing", (x, y, z), (width, 0.11, height), "slate", 0.055)
    cube(f"{name} | display", (x, y - 0.061, z), (width - 0.11, 0.012, height - 0.12), "screen", 0.025)
    cube(f"{name} | status", (x + width * 0.31, y - 0.069, z - height * 0.31),
         (0.045, 0.014, 0.035), "screen_glow", 0.008)
    cube(f"{name} | stem", (x, y + 0.035, z - height * 0.57), (0.08, 0.09, 0.22), "gray", 0.02)
    cube(f"{name} | foot", (x, y + 0.015, z - height * 0.73), (0.34, 0.24, 0.045), "gray", 0.018)


def chair(x=-0.1, y=-0.92):
    cylinder("Operator chair | five-star base", (x, y, 0.17), (0.88, 0.88, 0.08), "slate", 5)
    cylinder("Operator chair | column", (x, y, 0.39), (0.11, 0.11, 0.42), "gray", 12)
    cube("Operator chair | seat", (x, y, 0.66), (0.72, 0.68, 0.18), "blue", 0.08)
    cube("Operator chair | back", (x, y + 0.29, 1.03), (0.68, 0.16, 0.68), "blue", 0.09)
    for side in (-1, 1):
        cube(f"Operator chair | arm {side:+d}", (x + side * 0.36, y + 0.02, 0.88),
             (0.09, 0.45, 0.1), "gray", 0.035)


def desk(width=2.1, depth=1.05, top=0.94):
    cube("Workstation | desktop", (0, 0.48, top), (width, depth, 0.12), "warm", 0.055)
    for x in (-width * 0.42, width * 0.42):
        cube(f"Workstation | leg {x:+.2f}", (x, 0.48, top * 0.49), (0.12, depth * 0.82, top * 0.92), "gray")


def keyboard(y=-0.02):
    cube("Keyboard | case", (0, y, 1.04), (0.72, 0.25, 0.055), "slate", 0.025)
    for row in range(3):
        cube(f"Keyboard | key row {row + 1}", (0, y - 0.065 + row * 0.06, 1.071),
             (0.57, 0.018, 0.008), "mist", 0.003)


def rack(name, x=0, y=0.75, height=1.95, bays=5):
    cube(f"{name} | chassis", (x, y, height / 2), (0.86, 0.72, height), "slate", 0.07)
    for i in range(bays):
        z = 0.3 + i * ((height - 0.58) / max(1, bays - 1))
        cube(f"{name} | tray {i + 1:02d}", (x, y - 0.376, z), (0.69, 0.035, 0.17), "gray", 0.018)
        cube(f"{name} | indicator {i + 1:02d}", (x + 0.25, y - 0.4, z), (0.055, 0.018, 0.025), "screen_glow", 0.006)


def add_planter(x, y, size=0.62):
    cylinder("Planter | ceramic pot", (x, y, 0.34), (size, size, 0.68), "mist", 12, 0.035)
    cylinder("Planter | soil", (x, y, 0.69), (size * 0.82, size * 0.82, 0.04), "slate", 12, 0)
    cylinder("Planter | stem", (x, y, 1.04), (0.09, 0.09, 0.7), "leaf", 8, 0)
    for i, (dx, dy, z) in enumerate(((-0.22, 0, 1.23), (0.2, 0.04, 1.34), (0, -0.2, 1.46), (0.02, 0.2, 1.16)), 1):
        leaf = sphere(f"Planter | leaf {i}", (x + dx, y + dy, z), (0.28, 0.22, 0.58), "leaf", 10, 6)
        leaf.rotation_euler[1] = math.radians(-22 if i % 2 else 22)


def build_room():
    global COLLECTION, ACTIVE_ROOT
    COLLECTION = new_collection("01 | Architecture")
    ACTIVE_ROOT = None
    span = ROOM_HALF * 2
    cube("Room | floor slab", (0, 0, -0.16), (span, span, 0.32), "floor", 0)
    half, wall_h = ROOM_HALF, WALL_HEIGHT
    cube("Room | north glazing", (0, half, wall_h / 2), (span, 0.1, wall_h), "glass", 0)
    cube("Room | west glazing", (-half, 0, wall_h / 2), (0.1, span, wall_h), "glass", 0)
    cube("Room | east glazing", (half, 0, wall_h / 2), (0.1, span, wall_h), "glass", 0)
    cube("Room | south glazing left", (-7, -half, wall_h / 2), (10, 0.1, wall_h), "glass", 0)
    cube("Room | south glazing right", (7, -half, wall_h / 2), (10, 0.1, wall_h), "glass", 0)
    cube("Room | entry transom", (0, -half, 3.5), (4, 0.1, 1.2), "glass", 0)
    for x, y, sx, sy in ((-half, 0, 0.22, span), (half, 0, 0.22, span), (0, -half, span, 0.22), (0, half, span, 0.22)):
        cube(f"Room | perimeter rail {x:+.1f},{y:+.1f}", (x, y, wall_h + 0.05), (sx, sy, 0.3), "gray", 0.045)
    for edge in (-8, -3, 3, 8):
        for x, y, sx, sy in ((edge, -half, 0.09, 0.12), (edge, half, 0.09, 0.12),
                             (-half, edge, 0.12, 0.09), (half, edge, 0.12, 0.09)):
            cube(f"Room | glass mullion {x:+.1f},{y:+.1f}", (x, y, wall_h / 2), (sx, sy, wall_h), "gray", 0.012)
    cube("Entry | left leaf", (-1, -half + 0.02, 1.45), (1.88, 0.075, 2.9), "glass", 0)
    cube("Entry | right leaf", (1, -half + 0.02, 1.45), (1.88, 0.075, 2.9), "glass", 0)

    control = "20 | Main Control"
    COLLECTION = new_collection(control)
    cube("Control | desk top", (0, -9.0, 0.98), (5.5, 1.2, 0.16), "warm", 0.07)
    for x in (-2.2, 2.2):
        cube(f"Control | pedestal {x:+.1f}", (x, -9.0, 0.48), (0.52, 0.88, 0.86), "gray", 0.06)
    for i, x in enumerate((-1.65, 0, 1.65), 1):
        monitor(f"Control | monitor {i}", x, -8.8, 1.83, 1.28, 0.82)
    chair(0, -10.05)
    COLLECTION.objects.get("Operator chair | five-star base").name = "Control | operator chair base"
    cube("Control | keyboard tray", (0, -9.4, 1.06), (0.7, 0.25, 0.06), "slate", 0.02)

    COLLECTION = new_collection("21 | Server beside control")
    rack("Control server", 4.35, -9.0, 2.35, 6)

    COLLECTION = new_collection("22 | Lounge")
    cube("Lounge | rug", (-7.2, -9.4, 0.025), (5.4, 4.8, 0.05), "mist", 0.15)
    cube("Lounge | sofa base", (-7.4, -10.3, 0.38), (3.3, 0.95, 0.54), "blue", 0.15)
    cube("Lounge | sofa back", (-7.4, -10.7, 0.88), (3.3, 0.2, 0.72), "slate", 0.09)
    for x in (-8.95, -5.85):
        cube(f"Lounge | arm {x:+.2f}", (x, -10.3, 0.69), (0.2, 0.95, 0.54), "blue", 0.08)
    cylinder("Lounge | table top", (-7.4, -8.45, 0.62), (1.3, 0.82, 0.12), "warm", 20, 0.025)
    cylinder("Lounge | table pedestal", (-7.4, -8.45, 0.31), (0.14, 0.14, 0.5), "gray", 12, 0.01)
    add_planter(-9.5, -8.2, 0.6)
    add_planter(-5.1, -10.8, 0.58)

    COLLECTION = new_collection("23 | Cat cafe")
    before = set(bpy.data.objects)
    bpy.ops.import_scene.gltf(filepath=str(SOURCE / "CatCaffe.glb"))
    imported = set(bpy.data.objects) - before
    cafe_root = next((obj for obj in imported if obj.name == "cat-cafe-corner"), None)
    if cafe_root is None:
        raise RuntimeError("CatCaffe.glb is missing its cat-cafe-corner root")
    for obj in imported:
        for collection in list(obj.users_collection):
            collection.objects.unlink(obj)
        COLLECTION.objects.link(obj)
    cafe_root.location = (7.5, -9.4, 0)
    cafe_root["threadspireId"] = "cat-cafe"
    cafe_root["sourceAsset"] = "assets/3d/threadspire/source/CatCaffe.glb"

    COLLECTION = new_collection("24 | Cat avatar")
    before = set(bpy.data.objects)
    bpy.ops.import_scene.gltf(filepath=str(MODELS / "cat.glb"))
    avatar = set(bpy.data.objects) - before
    avatar_root = next((obj for obj in avatar if obj.name == "cat-standing-calico"), None)
    if avatar_root is None:
        raise RuntimeError("cat.glb is missing its cat-standing-calico root")
    for obj in avatar:
        for collection in list(obj.users_collection):
            collection.objects.unlink(obj)
        COLLECTION.objects.link(obj)
        obj["isAvatar"] = True
    avatar_root.name = "threadspire-actor-cat"
    avatar_root.location = (0, -7.5, 0)
    avatar_root.scale = (1.2, 1.2, 1.2)
    avatar_root["threadspireId"] = "threadspire-actor-cat"
    avatar_root["sourceAsset"] = "internal/viewer/static/models/cat.glb"

    # Low dividers mark the work pods while leaving the aisle side open.
    for ident, (x, y, side) in enumerate(layout(), 1):
        coll = new_collection(f"{ident:02d} | {CHAIN_NAMES[ident - 1]} | boundaries")
        COLLECTION = coll
        if side == "north":
            cube(f"Zone {ident:02d} | rear divider", (x, y + STATION_SIZE / 2 - 0.02, 0.48),
                 (STATION_SIZE, 0.12, 0.96), "mist", 0.035)
            for dx in (-1, 1):
                cube(f"Zone {ident:02d} | side divider {dx:+d}",
                     (x + dx * (STATION_SIZE / 2 + 0.01), y, 0.48),
                     (0.12, STATION_SIZE, 0.96), "blue", 0.035)
        else:
            cube(f"Zone {ident:02d} | outer divider",
                 (x + (STATION_SIZE / 2 - 0.02 if x < 0 else -STATION_SIZE / 2 + 0.02), y, 0.48),
                 (0.12, STATION_SIZE, 0.96), "mist", 0.035)
            for dy in (-1, 1):
                cube(f"Zone {ident:02d} | side divider {dy:+d}",
                     (x, y + dy * (STATION_SIZE / 2 + 0.01), 0.48),
                     (STATION_SIZE, 0.12, 0.96), "blue", 0.035)


def layout():
    result = [(x, 9.0, "north") for x in NORTH_CENTERS]
    result += [(-8.8, y, "west") for y in reversed(SIDE_CENTERS)]
    result += [(8.8, y, "east") for y in SIDE_CENTERS]
    return result


def chain_slug(name):
    return name.casefold().replace(" ", "-")


def waypoint(name, loc, chain_id=""):
    obj = bpy.data.objects.new(name, None)
    COLLECTION.objects.link(obj)
    obj.empty_display_type = "SPHERE"
    obj.empty_display_size = 0.12
    obj.location = loc
    obj["navigationId"] = name
    if chain_id:
        obj["chainId"] = f"{chain_id:02d}"
    return obj


def station_point(x, y, side, local_x, local_y, z=0.03):
    yaw = {"north": 0, "west": math.pi / 2, "east": -math.pi / 2}[side]
    return (x + math.cos(yaw) * local_x - math.sin(yaw) * local_y,
            y + math.sin(yaw) * local_x + math.cos(yaw) * local_y, z)


def add_navigation():
    global COLLECTION
    COLLECTION = new_collection("30 | Navigation paths")
    nodes, neighbors = {}, {}

    def add_node(name, loc, chain_id=""):
        obj = waypoint(name, loc, int(chain_id) if chain_id else "")
        nodes[name] = obj
        neighbors[name] = set()

    def join(a, b):
        neighbors[a].add(b)
        neighbors[b].add(a)

    add_node("nav-hub-center", (0, 0, 0.03))
    add_node("nav-loop-south-center", (0, -AISLE_EDGE, 0.03))
    add_node("nav-control-entry", (0, -7.5, 0.03))
    add_node("nav-loop-south-west", (-AISLE_EDGE, -AISLE_EDGE, 0.03))
    add_node("nav-loop-south-east", (AISLE_EDGE, -AISLE_EDGE, 0.03))
    add_node("nav-loop-north-west", (-AISLE_EDGE, AISLE_EDGE, 0.03))
    add_node("nav-loop-north-east", (AISLE_EDGE, AISLE_EDGE, 0.03))
    join("nav-hub-center", "nav-loop-south-center")
    join("nav-loop-south-center", "nav-loop-south-west")
    join("nav-loop-south-center", "nav-loop-south-east")
    join("nav-loop-south-west", "nav-loop-north-west")
    join("nav-loop-south-east", "nav-loop-north-east")
    join("nav-control-entry", "nav-loop-south-center")

    north = []
    for ident, x in enumerate(NORTH_CENTERS, 1):
        name = f"nav-spine-north-{ident:02d}"
        add_node(name, (x, AISLE_EDGE, 0.03))
        north.append(name)
    join("nav-loop-north-west", north[0])
    join("nav-loop-north-east", north[-1])
    for a, b in zip(north, north[1:]):
        join(a, b)

    side_spines = {}
    for side, x, near, far in (("west", -AISLE_EDGE, "nav-loop-north-west", "nav-loop-south-west"),
                               ("east", AISLE_EDGE, "nav-loop-north-east", "nav-loop-south-east")):
        spine = [near]
        for index, y in enumerate(reversed(SIDE_CENTERS), 1):
            name = f"nav-spine-{side}-{index:02d}"
            add_node(name, (x, y, 0.03))
            spine.append(name)
        spine.append(far)
        for a, b in zip(spine, spine[1:]):
            join(a, b)
        side_spines[side] = spine[1:-1]

    for ident, (x, y, side) in enumerate(layout(), 1):
        chain_id = f"{ident:02d}"
        slug = chain_slug(CHAIN_NAMES[ident - 1])
        entry = station_point(x, y, side, 0, -STATION_SIZE / 2 - 0.03)
        if side == "north":
            spine = north[(ident - 1) % len(NORTH_CENTERS)]
        else:
            first_id = 8 if side == "west" else 12
            station_index = (ident - first_id) % len(SIDE_CENTERS)
            if side == "east":
                station_index = len(SIDE_CENTERS) - station_index - 1
            spine = side_spines[side][station_index]
        entry_name = f"nav-chain-{chain_id}-{slug}-entry"
        add_node(entry_name, entry, chain_id)
        join(spine, entry_name)

        if ident == 7:
            toe = station_point(x, y, side, 0.98, -0.98)
            toe_name = "nav-chain-07-privesc-stair-toe"
            add_node(toe_name, toe, chain_id)
            join(entry_name, toe_name)
            previous = toe_name
            for step in range(6):
                step_y = -0.75 + step * 0.35
                top = 0.19 * (step + 1)
                step_name = f"nav-chain-07-privesc-step-{step + 1:02d}"
                add_node(step_name, station_point(x, y, side, 0.98, step_y, top + 0.03), chain_id)
                join(previous, step_name)
                previous = step_name
            platform = "nav-chain-07-privesc-platform"
            add_node(platform, station_point(x, y, side, 0.98, 1.3, 1.25), chain_id)
            join(previous, platform)

    for name, obj in nodes.items():
        obj["nextWaypointIds"] = json.dumps(sorted(neighbors[name]))


def base_station(ident):
    cube("Station | rug", (0, 0, 0.035), (STATION_SIZE, STATION_SIZE, 0.07), "warm", 0.12)
    desk(2.05, 1.0, 0.95)
    chair()
    monitor("Station | primary display", 0, 0.76, 1.78, 0.96, 0.68)
    keyboard()
    if ident in (1, 3, 4, 10, 13, 15):
        monitor("Station | secondary display", -0.68, 0.75, 1.7, 0.7, 0.52)


def chain_equipment(ident):
    if ident == 1:
        cylinder("Recon | sensor pedestal", (0.98, 0.65, 0.36), (0.62, 0.62, 0.72), "slate", 12)
        sphere("Recon | optical dome", (0.98, 0.65, 0.82), (0.58, 0.58, 0.46), "blue")
        cylinder("Recon | sensor ring", (0.98, 0.65, 1.09), (0.76, 0.76, 0.09), "gray", 20)
        cube("Recon | folded drone case", (-0.98, 0.6, 0.31), (0.82, 0.68, 0.48), "mist", 0.08)
    elif ident == 2:
        rack("Enumeration | scan rack", 0.98, 0.6, 2.15, 6)
        cube("Enumeration | switch", (-0.98, 0.61, 1.2), (0.85, 0.6, 0.28), "blue", 0.04)
        for i in range(5):
            cylinder(f"Enumeration | port {i + 1}", (-1.27 + i * 0.14, 0.29, 1.2), (0.055, 0.03, 0.055), "mist", 8, 0)
    elif ident == 3:
        cube("Vulnerability | test bed", (0.97, 0.58, 0.56), (1.02, 0.88, 0.98), "mist", 0.12)
        cube("Vulnerability | scan bridge", (0.97, 0.58, 1.23), (0.72, 0.16, 0.18), "blue", 0.05)
        for i in range(3):
            cylinder(f"Vulnerability | sensor {i + 1}", (0.64 + i * 0.32, 0.58, 1.38), (0.1, 0.1, 0.17), "gray", 12)
    elif ident == 4:
        cube("Web | compact tower", (0.98, 0.58, 0.58), (0.55, 0.66, 1.08), "mist", 0.08)
        cube("Web | tower vent", (0.98, 0.235, 0.64), (0.31, 0.02, 0.55), "slate", 0.025)
        cube("Web | test device", (-0.98, 0.62, 0.34), (0.74, 0.54, 0.48), "blue", 0.06)
    elif ident == 5:
        cube("Exploit | isolation bench", (0.98, 0.57, 0.72), (1.0, 0.86, 1.35), "slate", 0.12)
        cube("Exploit | shielded lid", (0.98, 0.57, 1.43), (0.88, 0.72, 0.12), "mist", 0.06)
        cube("Exploit | tool drawer", (-0.98, 0.6, 0.38), (0.74, 0.7, 0.62), "gray", 0.07)
    elif ident == 6:
        cylinder("Password | test drum", (0.98, 0.61, 0.82), (0.78, 0.78, 1.52), "slate", 20)
        cylinder("Password | drum collar", (0.98, 0.61, 1.25), (0.86, 0.86, 0.14), "blue", 20)
        cube("Password | token reader", (-0.98, 0.6, 0.38), (0.76, 0.65, 0.62), "mist", 0.08)
        cylinder("Password | reader well", (-0.98, 0.25, 0.75), (0.26, 0.08, 0.26), "slate", 16)
    elif ident == 7:
        for i in range(6):
            height = 0.19 * (i + 1)
            cube(f"PrivEsc | stair step {i + 1:02d}", (0.98, -0.75 + i * 0.35, height / 2),
                 (1.05, 0.38, height), "gray", 0.025)
        cube("PrivEsc | landing", (0.98, 1.3, 1.14), (1.35, 1.2, 0.16), "blue", 0.06)
        for x in (0.36, 1.6):
            cube(f"PrivEsc | platform post {x:.2f}", (x, 1.64, 1.53), (0.08, 0.08, 0.78), "gray", 0.02)
        cube("PrivEsc | handrail", (0.98, 1.64, 1.92), (1.35, 0.08, 0.08), "gray", 0.035)
    elif ident == 8:
        cube("Active Directory | relation board", (0.98, 0.72, 1.36), (1.05, 0.16, 1.42), "mist", 0.05)
        for i, (x, z) in enumerate(((0.63, 1.75), (1.0, 1.75), (1.37, 1.75), (0.75, 1.12), (1.2, 1.12)), 1):
            sphere(f"Active Directory | node {i}", (x, 0.61, z), (0.19, 0.12, 0.19), "blue", 10, 6)
        cube("Active Directory | access reader", (-0.98, 0.61, 0.55), (0.52, 0.45, 0.9), "slate", 0.06)
    elif ident == 9:
        for i, x in enumerate((0.62, 0.98, 1.34), 1):
            cube(f"Pivot | relay node {i}", (x, 0.62, 0.58), (0.28, 0.5, 1.08), "blue", 0.06)
            sphere(f"Pivot | relay indicator {i}", (x, 0.35, 1.18), (0.12, 0.05, 0.12), "mist", 10, 6)
        cube("Pivot | bridge", (0.98, 0.62, 1.34), (1.26, 0.11, 0.1), "gray", 0.035)
    elif ident == 10:
        cube("Reporting | document scanner", (0.98, 0.58, 0.56), (0.92, 0.75, 0.98), "mist", 0.08)
        cube("Reporting | feed tray", (0.98, 0.13, 1.0), (0.72, 0.16, 0.05), "gray", 0.015)
        cube("Reporting | archive drawers", (-0.98, 0.62, 0.78), (0.78, 0.75, 1.46), "slate", 0.06)
        for z in (0.38, 0.75, 1.12):
            cube(f"Reporting | drawer pull {z:.2f}", (-0.98, 0.23, z), (0.34, 0.04, 0.055), "mist", 0.012)
    elif ident == 11:
        cube("Shells | secure terminal", (0.98, 0.62, 0.58), (0.9, 0.68, 1.08), "slate", 0.07)
        cube("Shells | receiver hood", (0.98, 0.62, 1.26), (0.94, 0.72, 0.16), "blue", 0.05)
        cylinder("Shells | cable drum", (-0.98, 0.62, 0.48), (0.7, 0.7, 0.82), "gray", 16)
    elif ident == 12:
        cube("CMD | command console", (0.98, 0.62, 0.52), (0.94, 0.72, 0.9), "blue", 0.08)
        monitor("CMD | auxiliary display", 0.98, 0.58, 1.52, 0.78, 0.5)
        cube("CMD | physical key deck", (-0.98, 0.62, 0.54), (0.82, 0.62, 0.92), "mist", 0.07)
        for z in (0.34, 0.56, 0.78):
            cube(f"CMD | key deck slot {z:.2f}", (-0.98, 0.29, z), (0.52, 0.025, 0.08), "slate", 0.01)
    elif ident == 13:
        rack("Network analysis | capture rack", 0.98, 0.62, 1.95, 4)
        cube("Network analysis | patch panel", (-0.98, 0.62, 0.72), (0.94, 0.22, 1.34), "mist", 0.05)
        for i in range(6):
            cylinder(f"Network analysis | port {i + 1}", (-1.31 + i * 0.13, 0.49, 0.76), (0.06, 0.05, 0.06), "slate", 8, 0)
    elif ident == 14:
        for i, x in enumerate((0.64, 0.98, 1.32), 1):
            cylinder(f"Cryptography | rotor {i}", (x, 0.62, 0.76), (0.32, 0.32, 0.84), "blue" if i == 1 else "gray", 16)
            cylinder(f"Cryptography | rotor axle {i}", (x, 0.62, 0.76), (0.12, 0.12, 0.94), "mist", 12)
        cube("Cryptography | key case", (-0.98, 0.62, 0.62), (0.92, 0.7, 1.1), "slate", 0.1)
        cylinder("Cryptography | locking ring", (-0.98, 0.24, 0.7), (0.58, 0.12, 0.58), "mist", 20)
    elif ident == 15:
        cube("Social Engineering | comms console", (0.98, 0.62, 0.58), (0.9, 0.68, 1.08), "mist", 0.08)
        monitor("Social Engineering | call display", 0.98, 0.58, 1.35, 0.7, 0.42)
        cylinder("Social Engineering | headset stand", (-0.98, 0.62, 0.76), (0.16, 0.16, 0.88), "gray", 12)
        sphere("Social Engineering | headset arch", (-0.98, 0.62, 1.2), (0.52, 0.18, 0.5), "slate", 12, 8)
        cube("Social Engineering | mic boom", (-0.74, 0.49, 1.06), (0.38, 0.07, 0.06), "blue", 0.025)


def export_selected(path, objects):
    bpy.ops.object.select_all(action="DESELECT")
    for obj in objects:
        obj.select_set(True)
    bpy.context.view_layer.objects.active = objects[0]
    bpy.ops.export_scene.gltf(filepath=str(path), export_format="GLB", use_selection=True,
                              export_apply=True, export_extras=True, export_yup=True)


def build_stations():
    global COLLECTION, ACTIVE_ROOT
    placements = layout()
    for ident, (x, y, side) in enumerate(placements, 1):
        name = CHAIN_NAMES[ident - 1]
        collection = new_collection(f"{ident:02d} | {name}")
        COLLECTION = collection
        slug = chain_slug(name)
        root = bpy.data.objects.new(f"chain-{ident:02d}-{slug}", None)
        collection.objects.link(root)
        root["chainId"] = f"{ident:02d}"
        root["chainName"] = name
        root["threadspireId"] = root.name
        ACTIVE_ROOT = root
        base_station(ident)
        chain_equipment(ident)
        parts = list(collection.objects)
        root.location = (0, 0, 0)
        yaw = {"north": 0, "west": math.pi / 2, "east": -math.pi / 2}[side]
        chain_path = CHAINS / f"{ident:02d}_{name.replace(' ', '_').replace('/', '-')}.glb"
        export_selected(chain_path, parts)
        root.location = (x, y, 0)
        root.rotation_euler.z = yaw
        root["zoneSide"] = side
    ACTIVE_ROOT = None


def setup_scene():
    global MATERIALS
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)
    for coll in list(bpy.data.collections):
        if coll.users == 0:
            bpy.data.collections.remove(coll)
    MATERIALS = {key: material(key.title(), value, alpha=0.2 if key == "glass" else 1)
                 for key, value in PALETTE.items() if key != "glass"}
    MATERIALS["glass"] = material("Glass | blue gray", PALETTE["mist"], 0.18, 0.19)
    (CHAINS).mkdir(parents=True, exist_ok=True)
    ROOM.parent.mkdir(parents=True, exist_ok=True)
    MODELS.mkdir(parents=True, exist_ok=True)


def add_camera_and_render():
    global COLLECTION
    setup = new_collection("90 | Review camera")
    COLLECTION = setup
    cam_data = bpy.data.cameras.new("ThreadSpire | isometric review")
    cam = bpy.data.objects.new("ThreadSpire | isometric review", cam_data)
    setup.objects.link(cam)
    cam.location = (42, -48, 39)
    target = Vector((0, 0, 2.3))
    cam.rotation_euler = (target - cam.location).to_track_quat("-Z", "Y").to_euler()
    cam_data.type = "ORTHO"
    cam_data.ortho_scale = 43
    cam_data.clip_end = 150
    bpy.context.scene.camera = cam


def save_exports():
    bpy.context.preferences.filepaths.save_version = 0
    room_collections = ("01 | Architecture", "20 | Main Control", "21 | Server beside control", "22 | Lounge", "23 | Cat cafe")
    all_arch = []
    for collection in bpy.data.collections:
        if collection.name in room_collections or collection.name.endswith("| boundaries"):
            all_arch.extend(collection.objects)
    export_selected(ROOM, all_arch)
    export_selected(FINAL_GLB, [obj for obj in bpy.context.scene.objects if obj.type != "CAMERA" and not obj.get("isAvatar")])
    scene = bpy.context.scene
    scene.unit_settings.system = "METRIC"
    scene.render.engine = "BLENDER_WORKBENCH"
    scene.render.resolution_x = 1400
    scene.render.resolution_y = 1100
    scene.render.resolution_percentage = 100
    scene.display.shading.color_type = "MATERIAL"
    scene.display.shading.show_cavity = True
    scene.display.shading.show_shadows = True
    scene.render.image_settings.file_format = "PNG"
    hidden = []
    for obj in scene.objects:
        if obj.name.startswith(("Room | north glazing", "Room | west glazing", "Room | east glazing",
                               "Room | south glazing", "Room | glass mullion",
                               "Room | perimeter rail", "Entry |")):
            hidden.append(obj)
            obj.hide_render = True
    scene.render.filepath = str(PREVIEW)
    bpy.ops.render.render(write_still=True)
    for obj in hidden:
        obj.hide_render = False
    scene.render.engine = "BLENDER_WORKBENCH"
    bpy.ops.wm.save_as_mainfile(filepath=str(BLEND))


def main():
    setup_scene()
    build_room()
    build_stations()
    add_navigation()
    add_camera_and_render()
    save_exports()
    print(f"Built one room GLB and {len(CHAIN_NAMES)} independent chain GLBs.")


if __name__ == "__main__":
    main()
