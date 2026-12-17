# Renders public/katana.webp. Needs Python 3.11 and: pip install "bpy>=4.2,<4.6"
# Run: python katana.py "$PWD/katana.png" 1540 2200 160
# Then crop to the blade, scale to 1700px high and save as WebP. Hero.tsx has the aspect ratio.
import bpy,bmesh,math,sys
from mathutils import Vector
out=sys.argv[1]; W=int(sys.argv[2]); H=int(sys.argv[3]); S=int(sys.argv[4])
bpy.ops.wm.read_factory_settings(use_empty=True)
sc=bpy.context.scene
root=bpy.data.objects.new("root",None); sc.collection.objects.link(root)
def add(name,verts,faces,mat,uvs=None,smooth=False):
    me=bpy.data.meshes.new(name); me.from_pydata(verts,[],faces); me.update()
    if uvs:
        l=me.uv_layers.new(); 
        for lp in me.loops: l.data[lp.index].uv=uvs[lp.vertex_index]
    for p in me.polygons: p.use_smooth=smooth
    o=bpy.data.objects.new(name,me); sc.collection.objects.link(o); o.data.materials.append(mat); o.parent=root
    bm=bmesh.new(); bm.from_mesh(me); bmesh.ops.recalc_face_normals(bm,faces=bm.faces); bm.to_mesh(me); bm.free()
    return o
def mat(name,col,metal,rough):
    m=bpy.data.materials.new(name); m.use_nodes=True; b=m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value=(*col,1); b.inputs["Metallic"].default_value=metal; b.inputs["Roughness"].default_value=rough
    return m,b
# --- steel with a hamon
steel,b=mat("steel",(.55,.55,.6),1,.16); nt=steel.node_tree; N=nt.nodes; L=nt.links
uv=N.new("ShaderNodeUVMap"); sep=N.new("ShaderNodeSeparateXYZ"); L.new(uv.outputs[0],sep.inputs[0])
noi=N.new("ShaderNodeTexNoise"); noi.noise_dimensions='1D'; noi.inputs["Scale"].default_value=26; noi.inputs["Detail"].default_value=3; L.new(sep.outputs[1],noi.inputs["W"])
def M(op,a,bv):
    n=N.new("ShaderNodeMath"); n.operation=op
    for i,x in enumerate((a,bv)):
        if isinstance(x,(int,float)): n.inputs[i].default_value=x
        else: L.new(x,n.inputs[i])
    return n.outputs[0]
wave=M('ADD',M('MULTIPLY',noi.outputs[0],.34),.58)         # u of the temper line
d=M('SUBTRACT',sep.outputs[0],wave)
mr=N.new("ShaderNodeMapRange"); L.new(d,mr.inputs[0]); mr.inputs[1].default_value=-.015; mr.inputs[2].default_value=.05; mr.inputs[3].default_value=.15; mr.inputs[4].default_value=.42
L.new(mr.outputs[0],b.inputs["Roughness"])
mc=N.new("ShaderNodeMapRange"); L.new(d,mc.inputs[0]); mc.inputs[1].default_value=-.015; mc.inputs[2].default_value=.05; mc.inputs[3].default_value=.22; mc.inputs[4].default_value=.85
cc=N.new("ShaderNodeCombineColor"); [L.new(mc.outputs[0],cc.inputs[i]) for i in range(3)]; L.new(cc.outputs[0],b.inputs["Base Color"])
iron,_=mat("iron",(.035,.03,.05),1,.34); collar,_=mat("collar",(.5,.45,.6),1,.25)
wrap,_=mat("wrap",(.012,.01,.02),0,.55); skin,sb=mat("skin",(.35,.32,.45),0,.5)
# --- blade
BL=13; A=1.15
def spine(z): return -A*(max(z,0)/BL)**2
sec=[(.5,0,1.0),(-.14,.135,.36),(-.44,.095,.06),(-.5,0,0),(-.44,-.095,.06),(-.14,-.135,.36)]
n=240; KL=1.75; V=[];U=[];F=[]
for i in range(n+1):
    z=BL*i/n; w=1-.26*(z/BL); t=1-.3*(z/BL); k=max(0,(z-(BL-KL))/KL)
    front=.5*w-w*(.35*k*k+.65*(1-math.sqrt(max(0,1-k*k)))) if k>0 else .5*w    # edge sweeps back to the spine
    for x,y,u in sec:
        X=x*w
        if k>0: X=-.5*w+(X+.5*w)*((front+.5*w)/w)
        V.append((X+spine(z),y*t*(1-k**3),z)); U.append((u,z/BL))
m=len(sec)
for i in range(n):
    for j in range(m): a=i*m+j;bq=i*m+(j+1)%m; F.append((a,bq,bq+m,a+m))
add("blade",V,F,steel,U)
def loft(name,rings,mt,smooth=True):
    V=[p for r in rings for p in r]; k=len(rings[0]); F=[(i*k+j,i*k+(j+1)%k,(i+1)*k+(j+1)%k,(i+1)*k+j) for i in range(len(rings)-1) for j in range(k)]
    F+=[tuple(range(k)),tuple(range((len(rings)-1)*k,len(rings)*k))]
    o=add(name,V,F,mt,None,smooth); return o
def ell(rx,ry,z,k=96,p=2.0): 
    r=[]
    for j in range(k):
        a=2*math.pi*j/k; c,s=math.cos(a),math.sin(a); r.append((rx*math.copysign(abs(c)**(2/p),c),ry*math.copysign(abs(s)**(2/p),s),z))
    return r
loft("habaki",[ell(.5,.17,-.1,p=3),ell(.56,.2,.0,p=3),ell(.55,.19,.78,p=3),ell(.52,.16,.82,p=3)],collar)
# --- guard: lobed disc with openings
def lobed(R,z,k=192): return [((R*(1+.035*math.cos(4*a)))*math.cos(a)*.96,(R*(1+.035*math.cos(4*a)))*math.sin(a),z) for a in [2*math.pi*j/k for j in range(k)]]
g=loft("tsuba",[lobed(1.36,-.10),lobed(1.46,-.13),lobed(1.5,-.2),lobed(1.5,-.27),lobed(1.46,-.34),lobed(1.36,-.37)],iron)
for a in (45,135,225,315):
    bpy.ops.mesh.primitive_cylinder_add(radius=.2,depth=2,location=(0.98*math.cos(math.radians(a)),0.98*math.sin(math.radians(a)),-.23)); c=bpy.context.object; c.parent=root; c.hide_render=True
    md=g.modifiers.new("b","BOOLEAN"); md.object=c; md.operation='DIFFERENCE'
loft("seppa",[ell(.74,.42,-.12),ell(.76,.44,-.06),ell(.74,.42,-.02)],collar)
loft("fuchi",[ell(.66,.42,-.36),ell(.7,.46,-.42),ell(.7,.46,-.95),ell(.66,.43,-1.0)],iron)
# --- handle with diamond wrap
HL=9.0
def hs(z): q=(-z-1)/HL; return 1-.1*math.sin(math.pi*min(max(q,0),1))
loft("core",[ell(.6*hs(z),.38*hs(z),z) for z in [-1-HL*i/60 for i in range(61)]],skin)
def ribbon(ph,dr):
    V=[];F=[];turns=6.5;n=900;hw=.235;layers=[(-hw,.0),(-hw*.8,.05),(0,.075),(hw*.8,.05),(hw,.0)]
    for i in range(n+1):
        t=i/n; z0=-1.05-HL*t; a=ph+dr*2*math.pi*turns*t
        lift=.035*(1+dr*math.cos(2*a))
        for dz,h in layers:
            z=z0+dz; s=hs(z); r=h+lift
            V.append(((.6*s+r)*math.cos(a),(.38*s+r)*math.sin(a),z))
    k=len(layers)
    for i in range(n):
        for j in range(k-1): F.append((i*k+j,i*k+j+1,(i+1)*k+j+1,(i+1)*k+j))
    add("rib",V,F,wrap,None,True)
for ph in (0,math.pi):
    for dr in (1,-1): ribbon(ph,dr)
root.rotation_euler=(math.radians(-13),math.radians(13),math.radians(-24))
# --- lights
def area(loc,tgt,size,sy,pw,col):
    l=bpy.data.lights.new("a","AREA"); l.shape='RECTANGLE'; l.size=size; l.size_y=sy; l.energy=pw; l.color=col
    o=bpy.data.objects.new("a",l); o.location=loc; o.rotation_euler=(Vector(tgt)-Vector(loc)).to_track_quat('-Z','Y').to_euler(); sc.collection.objects.link(o)
violet=(.2,.05,1); pale=(.7,.6,1)
area((8,4.5,6),(0,0,4),2.5,20,9000,violet); area((-8,4.5,5),(0,0,3),2.5,20,9000,violet)
area((6.5,1.2,8),(0,0,5),.7,20,2600,pale)        # hot line down the cutting edge
area((-6,1.5,-2),(0,0,-3),.6,10,900,pale)        # rim on guard and grip
area((5,-8,7),(0,0,5),1.0,18,900,pale)
area((-9,-10,9),(0,0,5),7,10,900,violet)         # reflection in the flat
area((-3,-9,-3),(0,0,-3),3,4,260,violet)
w=bpy.data.worlds.new("w"); sc.world=w; w.use_nodes=True; w.node_tree.nodes["Background"].inputs[0].default_value=(.05,.015,.25,1); w.node_tree.nodes["Background"].inputs[1].default_value=.35
cam=bpy.data.cameras.new("c"); cam.lens=42; co=bpy.data.objects.new("c",cam); sc.collection.objects.link(co); sc.camera=co
co.location=(0.2,-15.5,-1.6); co.rotation_euler=(Vector((1.0,0,4.3))-co.location).to_track_quat('-Z','Y').to_euler()
r=sc.render; r.engine='CYCLES'; sc.cycles.samples=S; sc.cycles.use_denoising=True; r.film_transparent=True; r.resolution_x=W; r.resolution_y=H; r.image_settings.file_format='PNG'; r.image_settings.color_mode='RGBA'; sc.view_settings.view_transform='AgX'; sc.view_settings.look='AgX - High Contrast'
try:
    p=bpy.context.preferences.addons['cycles'].preferences; p.compute_device_type='METAL'; p.get_devices(); [setattr(d,'use',True) for d in p.devices]; sc.cycles.device='GPU'
except Exception as e: print("cpu",e)
r.filepath=out; bpy.ops.render.render(write_still=True)
