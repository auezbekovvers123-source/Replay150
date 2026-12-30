"""Draws the Replay150 logo and writes every icon file that uses it.

Run from the repository root after a change to the logo or the version:
    python3 assets/make_icons.py
It needs numpy and Pillow. The results are committed, so builds do not need it.
"""
import re
import io, struct
import numpy as np
from PIL import Image
def smooth(d,w=1.0): return np.clip(0.5-d/w,0,1)
def draw(n, live=True):
    k=8 if n<=64 else 4; N=n*k; px=1/N
    y,x=np.mgrid[0:N,0:N]; X=(x+.5)/N*2-1; Y=(y+.5)/N*2-1
    small=n<=24; img=np.zeros((N,N,4))
    def over(rgb,a):
        a=np.clip(a,0,1)[...,None]; rgb=np.broadcast_to(np.array(rgb,float) if not hasattr(rgb,'shape') else rgb,(N,N,3))
        ao=a+img[...,3:]*(1-a); c=(rgb*a+img[...,:3]*img[...,3:]*(1-a))/np.maximum(ao,1e-9)
        img[...,:3]=c; img[...,3:]=ao
    e=px*2
    # plate: continuous-corner square
    m=0.0 if small else 0.06; s=1-m; p=5.0
    q=((np.abs(X)/s)**p+(np.abs(Y)/s)**p)**(1/p)-1
    t=(Y+1)/2
    top,low=((0x2b,0x36,0x38),(0x0d,0x13,0x15)) if live else ((0x45,0x48,0x4c),(0x23,0x25,0x28))
    g=np.array(top)[None,None]*(1-t[...,None])+np.array(low)[None,None]*t[...,None]
    over(g,smooth(q,e))
    if not small: # glass rim, brighter at the top
        rim=smooth(np.abs(q+0.012)-0.012,e)*(0.34*(1-t)**1.5+0.05); over((255,255,255),rim)
    # ring: the replay buffer, fading out into the past
    R=0.60 if small else 0.555; W=0.17 if small else 0.105
    r=np.hypot(X,Y); ang=(np.degrees(np.arctan2(X,-Y)))%360   # clockwise from the top
    head=45.; past=(head-ang)%360; span=338.
    f=np.clip(1-past/span,0,1); a=(0.03+0.97*f**1.15)*(past<=span)
    if small: a=(0.16+0.84*f)*(past<=span)
    c1,c2=(np.array((0x8c,0xf5,0xcf)),np.array((0x22,0xb8,0xa6))) if live else (np.array((0xd5,0xd8,0xdc)),np.array((0x8a,0x90,0x98)))
    ring=c1*f[...,None]+c2*(1-f[...,None])
    ringa=smooth(np.abs(r-R)-W,e)*a; over(ring,ringa)
    hx,hy=R*np.sin(np.radians(head)),-R*np.cos(np.radians(head)); hd=np.hypot(X-hx,Y-hy)
    # cap of the ring, then the bright moment
    tx=(X-hx)*np.cos(np.radians(head))+(Y-hy)*np.sin(np.radians(head))
    over(c1,smooth(hd-W,e)*(tx>-px))
    if not small:
        if live: over((0x8c,0xf5,0xcf),np.exp(-np.maximum(hd-0.15,0)**2/0.012)*0.30*(hd>0.15)*smooth(q,e))
        over(g,smooth(hd-0.205,e)); over((255,255,255) if live else (0xe8,0xea,0xed),smooth(hd-0.145,e))
    # play mark with soft corners, optically centred
    h=0.30 if small else 0.235; rr=0.05 if small else 0.06
    pts=[(-h*0.62,-h),(-h*0.62,h),(h*1.12,0)]
    d=np.full((N,N),-9.)
    for i in range(3):
        (ax,ay),(bx,by)=pts[i],pts[(i+1)%3]; ex,ey=bx-ax,by-ay; L=np.hypot(ex,ey)
        d=np.maximum(d,((X-ax)*-ey+(Y-ay)*ex)/L)
    # rounded: exact outside distance
    dd=np.full((N,N),9.)
    for i in range(3):
        (ax,ay),(bx,by)=pts[i],pts[(i+1)%3]; ex,ey=bx-ax,by-ay
        u=np.clip(((X-ax)*ex+(Y-ay)*ey)/(ex*ex+ey*ey),0,1); dd=np.minimum(dd,np.hypot(X-ax-u*ex,Y-ay-u*ey))
    dd=np.where(d<0,-dd,dd); over((255,255,255) if live else (0xe8,0xea,0xed),smooth(dd-rr,e))
    pm=img.copy(); pm[...,:3]*=pm[...,3:]
    pm=pm.reshape(n,k,n,k,4).mean((1,3)); al=pm[...,3:]; pm[...,:3]=pm[...,:3]/np.maximum(al,1e-9)
    pm[...,3]*=255; return Image.fromarray(np.clip(pm+.5,0,255).astype('uint8'),'RGBA')

def ico(path,sizes,live):
    data=[]
    for n in sizes:
        im=draw(n,live); b=io.BytesIO()
        if n>64: im.save(b,'PNG',optimize=True); data.append(b.getvalue()); continue
        row=np.asarray(im)[::-1,:,[2,1,0,3]].tobytes()   # Older parts of Windows expect small icons as bitmaps.
        data.append(struct.pack('<IiiHHIIiiII',40,n,n*2,1,32,0,len(row),0,0,0,0)+row+bytes((n+31)//32*4*n))
    out=struct.pack('<HHH',0,1,len(sizes)); at=6+16*len(sizes)
    for n,d in zip(sizes,data): out+=struct.pack('<BBBBHHII',n%256,n%256,0,0,1,32,len(d),at); at+=len(d)
    open(path,'wb').write(out+b''.join(data)); return data
def version_info(version):
    pad=lambda b: b+bytes(-len(b)%4)
    w=lambda t: (t+'\0').encode('utf-16-le')
    def node(key,value=b'',kids=(),text=0,size=None):
        head=pad(bytes(6)+w(key)); body=head+value
        for k in kids: body=pad(body)+k
        return struct.pack('<HHH',len(body),len(value) if size is None else size,text)+body[6:]
    a=[int(x) for x in version.split('.')]+[0]
    ms,ls=a[0]<<16|a[1],a[2]<<16|a[3]
    fixed=struct.pack('<13I',0xfeef04bd,0x10000,ms,ls,ms,ls,0x3f,0,0x40004,1,0,0,0)
    said={'FileDescription':'Replay150 Studio','ProductName':'Replay150 Studio','FileVersion':version,'ProductVersion':version,'InternalName':'Replay150','OriginalFilename':'Replay150.exe'}
    strings=[node(k,w(v),text=1,size=len(v)+1) for k,v in said.items()]
    return node('VS_VERSION_INFO',fixed,[node('StringFileInfo',kids=[node('040904b0',kids=strings,text=1)],text=1),node('VarFileInfo',kids=[node('Translation',struct.pack('<HH',0x409,1200))],text=1)])
def syso(path,sizes,icons,version):
    """An object file with Windows resources. Go links it into the program by its name."""
    group=struct.pack('<HHH',0,1,len(sizes))
    for i,(n,d) in enumerate(zip(sizes,icons)): group+=struct.pack('<BBBBHHIH',n%256,n%256,0,0,1,32,len(d),i+1)
    tree={3:{i+1:d for i,d in enumerate(icons)},14:{1:group},16:{1:version_info(version)}}
    folder=lambda n: struct.pack('<IIHHHH',0,0,0,0,0,n)
    count=sum(len(v) for v in tree.values())
    second=16+8*len(tree); third=second+sum(16+8*len(v) for v in tree.values()); leaf=third+24*count; blob=leaf+16*count
    top,mid,low,leaves,data,relocs=folder(len(tree)),b'',b'',b'',b'',b''
    for kind,items in tree.items():
        top+=struct.pack('<II',kind,0x80000000|second+len(mid)); mid+=folder(len(items))
        for name,d in items.items():
            mid+=struct.pack('<II',name,0x80000000|third+len(low))
            low+=folder(1)+struct.pack('<II',0x409,leaf+len(leaves))
            relocs+=struct.pack('<IIH',leaf+len(leaves),0,3)   # Address relative to the image.
            leaves+=struct.pack('<IIII',blob+len(data),len(d),0,0); data+=d+bytes(-len(d)%8)
    body=top+mid+low+leaves+data
    at=20+40; end=at+len(body); table=end+len(relocs)
    out=struct.pack('<HHIIIHH',0x8664,1,0,table,1,0,0)
    out+=struct.pack('<8sIIIIIIHHI',b'.rsrc',0,0,len(body),at,end,0,count,0,0x40000040)
    out+=body+relocs+struct.pack('<8sIhHBB',b'.rsrc',0,1,0,3,0)+struct.pack('<I',4)
    open(path,'wb').write(out)
if __name__=='__main__':
    sizes=[16,20,24,32,40,48,64,128,256]
    icons=ico('app.ico',sizes,True)
    ico('live.ico',[16,20,24,32,48],True); ico('idle.ico',[16,20,24,32,48],False)
    draw(512).save('assets/logo.png',optimize=True)
    syso('rsrc_windows_amd64.syso',sizes,icons,re.search(r'currentVersion = "v([\d.]+)',open('update.go').read())[1])
