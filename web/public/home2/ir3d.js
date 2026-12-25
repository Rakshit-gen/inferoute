/* three.js r160, MIT licence, loaded separately */
(function(){
const T=window.THREE;if(!T)return;
const C=h=>new T.Color(h),ss=(a,b,x)=>{x=Math.max(0,Math.min(1,(x-a)/(b-a)));return x*x*x*(x*(x*6-15)+10)},mix=(a,b,t)=>a+(b-a)*t;
function rr(w,d,r){const p=[],x=w/2-r,y=d/2-r,n=14;[[x,-y,-.5],[x,y,0],[-x,y,.5],[-x,-y,1]].forEach(c=>{for(let i=0;i<=n;i++){const t=(c[2]+i/n*.5)*Math.PI;const v=new T.Vector2(c[0]+Math.cos(t)*r,c[1]+Math.sin(t)*r);const l=p[p.length-1];if(!l||l.distanceTo(v)>1e-5)p.push(v)}});if(p[0].distanceTo(p[p.length-1])<1e-5)p.pop();return new T.Shape(p)}
// a slab lying flat: w along x, h up, d along z
/* identical slabs share one geometry: the scenes build hundreds of the same few sizes, and smoothing each one again was most of the setup time */const SLABS=new Map();
function slab(w,h,d,r,b,hole){b=b===undefined?Math.min(.06,h*.25):b;if(!hole){const k=w+'|'+h+'|'+d+'|'+r+'|'+b;let g=SLABS.get(k);if(!g){g=mk(w,h,d,r,b);SLABS.set(k,g)}return g}return mk(w,h,d,r,b,hole)}
function mk(w,h,d,r,b,hole){const s=rr(w-2*b,d-2*b,Math.max(.01,r-b));if(hole)s.holes.push(hole);const g=new T.ExtrudeGeometry(s,{depth:Math.max(.001,h-2*b),bevelEnabled:true,bevelThickness:b,bevelSize:b,bevelSegments:4,curveSegments:12});g.translate(0,0,-(h-2*b)/2);g.rotateX(-Math.PI/2);return smooth(g)}
function smooth(g){const p=g.attributes.position,n=p.count,fn=[],m=new Map(),a=new T.Vector3(),b=new T.Vector3(),c=new T.Vector3();for(let i=0;i<n;i+=3){a.fromBufferAttribute(p,i);b.fromBufferAttribute(p,i+1);c.fromBufferAttribute(p,i+2);const f=b.clone().sub(a).cross(c.clone().sub(a));const ar=f.length();f.normalize();for(let k=0;k<3;k++){fn.push([f,ar]);const q=Math.round(p.getX(i+k)*2e3)+'_'+Math.round(p.getY(i+k)*2e3)+'_'+Math.round(p.getZ(i+k)*2e3);if(!m.has(q))m.set(q,[]);m.get(q).push(i+k);fn[i+k].q=q}}const nr=new Float32Array(n*3);for(let i=0;i<n;i++){const v=new T.Vector3();for(const j of m.get(fn[i].q))if(fn[j][0].dot(fn[i][0])>.72)v.addScaledVector(fn[j][0],Math.sqrt(fn[j][1]));v.normalize();nr[i*3]=v.x;nr[i*3+1]=v.y;nr[i*3+2]=v.z}g.setAttribute('normal',new T.BufferAttribute(nr,3));return g}
function studio(ren,S,night){const sc=new T.Scene();const wall=C(night?(S.nw||'#0b0a09'):S.main).multiplyScalar(night?(S.nw?1:.35):.5);sc.background=wall;
const box=(x,y,z,w,h,c,i)=>{const m=new T.Mesh(new T.PlaneGeometry(w,h),new T.MeshBasicMaterial({color:C(c).multiplyScalar(i),side:T.DoubleSide}));m.position.set(x,y,z);m.lookAt(0,0,0);sc.add(m)};
box(-2,9,1,9,5,S.key,night?5:3.4);box(-9,3,4,2.2,8,S.key,night?5:3);box(9,2.5,-2,1.2,8,S.key,night?6:1.6);box(3,1,10,7,1.2,S.fill,night?1.2:.7);box(10,-1,2,6,8,S.g[2],night?.5:.35);box(0,-8,0,20,20,night?(S.nw||'#000000'):S.g[0],night?.6:.45);
const pm=new T.PMREMGenerator(ren),t=pm.fromScene(sc,.035).texture;pm.dispose();return t}
function mount(cv,name,S,opt){opt=opt||{};let ren;try{ren=new T.WebGLRenderer({canvas:cv,antialias:true,alpha:true,preserveDrawingBuffer:true,powerPreference:'high-performance'})}catch(e){return null}
ren.setClearColor(0,0);ren.toneMapping=T.LinearToneMapping;ren.shadowMap.enabled=true;ren.shadowMap.type=T.PCFSoftShadowMap;
const night=!!(opt.night||S.night),sc=new T.Scene(),cam=new T.PerspectiveCamera(26,1,.1,120);sc.environment=studio(ren,S,night);ren.toneMappingExposure=night?.92:.8;
const key=new T.DirectionalLight(C(S.key),night?1.2:1.9);key.position.set(-5,11,6);key.castShadow=true;key.shadow.mapSize.set(2048,2048);const e=name==='stream'||name==='dusk'?18:name==='fleet'||name==='run'?13:11;Object.assign(key.shadow.camera,{left:-e,right:e,top:e,bottom:-e,near:1,far:40});key.shadow.radius=7;key.shadow.bias=-.0006;key.shadow.normalBias=.03;sc.add(key);sc.add(new T.HemisphereLight(C(S.key),C(S.g[0]),night?.12:.5));
const floor=new T.Mesh(new T.PlaneGeometry(90,90),new T.ShadowMaterial({opacity:night?.6:.2,color:C(night?'#000000':S.g[2]).lerp(C(S.k?'#010716':S.dark),S.k?1:.55)}));floor.rotation.x=-Math.PI/2;floor.receiveShadow=true;sc.add(floor);
const mat=(c,o)=>new T.MeshPhysicalMaterial(Object.assign({color:C(c),roughness:.38,metalness:0,clearcoat:.55,clearcoatRoughness:.28,envMapIntensity:night?.9:.68},o||{}));
const add=(g,m,x,y,z,p)=>{const k=new T.Mesh(g,m);k.position.set(x||0,y||0,z||0);k.castShadow=k.receiveShadow=true;(p||sc).add(k);return k};
const X={T,sc,cam,key,floor,mat,add,S,night,ren,C};const api=SC[name](X,opt);let W=1,H=1;/* shaders compile off the main thread where the browser allows it; until then the page keeps the poster */let ok=false;const ready=(ren.compileAsync?ren.compileAsync(sc,cam):Promise.resolve()).catch(()=>{}).then(()=>{ok=true});
return {size(w,h,d){W=w;H=h;ren.setPixelRatio(d);ren.setSize(w,h,false);cam.aspect=w/h;api.frame&&api.frame(w/h);cam.updateProjectionMatrix()},ready,draw(t,p){api.draw(t,p);if(ok)ren.render(sc,cam)},
at(v){const q=new T.Vector3(v[0],v[1],v[2]).project(cam);return [(q.x+1)/2*W,(1-q.y)/2*H]},anchors:()=>api.anchors?api.anchors():[],set:v=>api.set&&api.set(v),info:()=>api.info?api.info():null,dispose(){sc.traverse(o=>{o.geometry&&o.geometry.dispose();o.material&&o.material.dispose&&o.material.dispose()});ren.dispose();ren.forceContextLoss&&ren.forceContextLoss()}}}
let sd=1;const rnd=()=>(sd=(sd*16807)%2147483647)/2147483647;
/* one studded server: pale slabs, a dot matrix on the faces you see, one light per slab */
function rack(X,o){const {add,mat,S,C}=X,G=new T.Group();X.sc.add(G);const w=o.w,n=o.n,h=.4,gp=.07,d=o.d||w;const body=mat(S.body,{roughness:.42,clearcoat:.4});for(let i=0;i<n;i++)add(slab(w,h,d,.2,.05),body,0,h/2+i*(h+gp),0,G);
const H=n*(h+gp)-gp,P=[],st=.135,nx=Math.round((w-.3)/st),nz=Math.round((d-.3)/st);for(let a=0;a<=nx;a++)for(let b=0;b<=nz;b++)P.push([(a/nx-.5)*(w-.3),H,(b/nz-.5)*(d-.3),n-1]);
for(let i=0;i<n;i++)for(let k=0;k<3;k++){const y=i*(h+gp)+.09+k*.11;for(let a=0;a<=nx;a++)if(o.noLed||k!==1||(o.left?a>3:a<nx-3))P.push([(a/nx-.5)*(w-.3),y,d/2,i]);for(let b=0;b<=nz;b++)P.push([-w/2,y,(b/nz-.5)*(d-.3),i])}
const sm=new T.MeshStandardMaterial({color:'#ffffff',roughness:.5,envMapIntensity:.5}),im=new T.InstancedMesh(new T.OctahedronGeometry(.037,1),sm,P.length),q=new T.Object3D(),c=new T.Color();P.forEach((p,i)=>{q.position.set(p[0],p[1],p[2]);q.updateMatrix();im.setMatrixAt(i,q.matrix);im.setColorAt(i,c.set(S.g[0]))});G.add(im);
const led=[];if(!o.noLed)for(let i=0;i<n;i++){const m=new T.MeshStandardMaterial({color:C(S.g[0]),roughness:.35,emissive:C((S.k&&S.k.led)||S.g[2]),emissiveIntensity:0});const k=new T.Mesh(slab(.3,.12,.06,.05,.02),m);k.position.set(o.left?.36-w/2:w/2-.36,h/2+i*(h+gp),d/2+.01);G.add(k);led.push(m)}
const Q=S.k||{},idle=C(o.idle?(Q.gw||o.idle):(Q.idle||'#A5BDE6')),hot=C(Q.hot||S.g[2]),off=C(Q.off||'#D5E1F5'),lo=C(Q.lo||'#CFDDF4'),ledc=C(Q.led||S.g[2]),bon=C(S.body),bof=C(Q.bof||'#F4F8FF');let last='';
return {G,H,w,d,draw(hl,lit,dn){const key=hl.toFixed(3)+lit.toFixed(3)+dn.toFixed(3);if(key===last)return;last=key;c.copy(idle).lerp(hot,hl*.9).lerp(off,dn);for(let i=0;i<P.length;i++)im.setColorAt(i,c);im.instanceColor.needsUpdate=true;body.color.copy(bon).lerp(bof,dn);led.forEach((m,i)=>{const v=Math.max(0,Math.min(1,lit-i))*(1-dn);m.color.copy(lo).lerp(ledc,v);m.emissiveIntensity=v*(Q.glow||.35)})}}}
/* a rounded route on the floor, sampled evenly */
function route(pts,r){const cp=new T.CurvePath(),v=pts.map(p=>new T.Vector3(p[0],p[2]||.07,p[1]));let a=v[0];for(let i=1;i<v.length;i++){if(i===v.length-1){cp.add(new T.LineCurve3(a,v[i]));break}const u=v[i].clone().sub(v[i-1]),z=v[i+1].clone().sub(v[i]),rr2=Math.min(r,u.length()/2,z.length()/2),b=v[i].clone().addScaledVector(u.normalize(),-rr2),e=v[i].clone().addScaledVector(z.normalize(),rr2);cp.add(new T.LineCurve3(a,b));cp.add(new T.QuadraticBezierCurve3(b,v[i],e));a=e}const P=cp.getSpacedPoints(160),L=cp.getLength();return {L,at(f,out){const x=Math.max(0,Math.min(.9999,f))*160,i=Math.floor(x);return out.copy(P[i]).lerp(P[i+1],x-i)}}}
function traces(X,R){const {S}=X,q=new T.Object3D(),v=new T.Vector3(),A=[];R.forEach(k=>{const n=Math.round(k.L/.2);for(let i=0;i<=n;i++){k.at(i/n,v);A.push([v.x,v.z])}});const im=new T.InstancedMesh(new T.CircleGeometry(.032,12),new T.MeshBasicMaterial({color:new T.Color((S.k&&S.k.trace)||'#8FAEE2'),toneMapped:false}),A.length);A.forEach((a,i)=>{q.position.set(a[0],.012,a[1]);q.rotation.x=-Math.PI/2;q.updateMatrix();im.setMatrixAt(i,q.matrix)});X.sc.add(im)}
function beads(X,n){const im=new T.InstancedMesh(new T.SphereGeometry(.105,20,16),new T.MeshPhysicalMaterial({color:X.C((X.S.k&&X.S.k.bead)||X.S.g[2]),emissive:X.C((X.S.k&&X.S.k.bead)||'#000000'),emissiveIntensity:X.S.k?.55:0,roughness:.25,clearcoat:1,envMapIntensity:.8}),n);im.castShadow=true;im.frustumCulled=false;X.sc.add(im);const q=new T.Object3D();return {put(i,p,s){q.position.copy(p);q.position.y=.13;q.scale.setScalar(Math.max(.0001,s));q.updateMatrix();im.setMatrixAt(i,q.matrix)},done(){im.instanceMatrix.needsUpdate=true}}}
const STR=[
{s:[0,1,2,3].map(i=>({to:i,lab:[1,2,3,4].map((n,j)=>j===i?n+' · next':''+n),lit:[2,2,2,2].map((x,j)=>j===i?3:x)}))},
{s:[{to:1,o:[3,1,4,2]},{to:0,o:[1,2,4,2]},{to:3,o:[2,2,4,1]},{to:2,o:[2,2,1,2]}].map(x=>({to:x.to,lab:x.o.map((n,j)=>n+' open'),tag:'fewest open',lit:x.o}))},
{s:[1,0,1,3,1,2].map(i=>({to:i,lab:['weight 1','weight 2','weight 1','weight 1'],lit:[2,4,2,2]})),big:1},
{s:[2,2].map(i=>({to:i,lab:['','','has this chat',''],lit:[2,2,5,2]}))},
{s:[{to:1,p:[1,2]},{to:0,p:[0,2]},{to:3,p:[3,0]}].map(x=>({to:x.to,p:x.p,lab:[0,1,2,3].map(j=>j===x.to?'quicker':x.p.includes(j)?'slower':''),lit:[2,2,1,2]}))}];
const SC={
/* five strategies, one gateway, four servers */
fleet(X){const {cam}=X,v=new T.Vector3(),xs=[-4.5,-1.5,1.5,4.5],R=xs.map(x=>{const k=rack(X,{w:1.72,n:6});k.G.position.set(x,0,-1.9);return k}),gw=rack(X,{w:3.3,d:2.7,n:2,noLed:1,idle:'#3E67A6'});gw.G.position.set(0,0,3.5);gw.draw(.35,0,0);
const rt=xs.map(x=>route([[x*.09,2.1],[x*.09,.75+Math.abs(x)*.03],[x,.75+Math.abs(x)*.03],[x,-1.0]],.35));traces(X,rt);const B=beads(X,24),hl=[0,0,0,0],lit=[2,2,2,2],pv=[0,0,0,0];let cur=0,t0=null,lt=0,big=0,st=0;const T0=2.5;
return {set(i){if(i!==cur){cur=i;t0=null}},info(){const q=STR[cur].s[st];return {k:cur*10+st,to:q.to,lab:q.lab,tag:q.tag,p:q.p}},
frame(a){const k=a<1?1.75:a<1.12?1.56:a<1.35?1.3:a<1.65?1.1:.96;cam.position.set(-8.6*k,9.4*k,16.6*k);cam.lookAt(-.35,1.25,.55)},
draw(t){if(t0===null)t0=t;const dt=Math.min(.1,Math.max(0,t-lt));lt=t;const D=STR[cur],e=(t-t0)/T0;st=Math.floor(e)%D.s.length;const f=e-Math.floor(e),q=D.s[st],kk=1-Math.exp(-dt*4.2);
big+=((D.big?1:0)-big)*kk;R[1].G.scale.set(1+big*.26,1+big*.1,1+big*.26);R.forEach((r,i)=>{const on=i===q.to?1:q.p&&q.p.includes(i)?.38:0;hl[i]+=(on-hl[i])*kk;lit[i]+=(q.lit[i]+(i===q.to&&f>.62?1:0)-lit[i])*kk;r.draw(hl[i],lit[i],0)});
for(let j=0;j<24;j++){if(j>5){B.put(j,v.set(0,-5,0),0);continue}const u=(f*T0-j*.17-.05)/1.35;if(u<=0||u>=1){B.put(j,v.set(0,-5,0),0);continue}const y=u<.5?2*u*u:1-Math.pow(-2*u+2,2)/2;rt[q.to].at(y,v);B.put(j,v,ss(0,.12,u)*(1-ss(.9,1,u)))}B.done()},
anchors(){return R.map((r,i)=>[r.G.position.x,r.H*r.G.scale.y+.38,-1.9]).concat([[0,.0,5.25]])}}},
/* the failover run. Everything is a pure function of the clock, so it plays, loops and scrubs without a jump */
run(X){const {cam}=X,v=new T.Vector3(),zs=[-4.1,0,4.1],R=zs.map(z=>{const k=rack(X,{w:1.72,n:8,left:1});k.G.position.set(4.6,0,z);return k}),gw=rack(X,{w:2.7,d:3.3,n:2,noLed:1,idle:'#3E67A6'}),ap=rack(X,{w:1.7,d:1.7,n:2,noLed:1});gw.G.position.set(-1.9,0,0);ap.G.position.set(-7.2,0,0);gw.draw(.35,0,0);ap.draw(0,0,0);
const inn=route([[-6.3,0],[-3.3,0]],.1),rt=zs.map(z=>route([[-.5,z*.12],[1.35,z*.12],[1.35,z],[3.7,z]],.45));traces(X,[inn].concat(rt));const NB=64,B=beads(X,NB),W=18,dt=.2,N=W/dt;
const sh=s=>{const d=ss(11.9,13.2,s)*(1-ss(25.2,27.2,s));return [.47+.47*d,.47*(1-d),.06]};const dest=k=>{const s=k*dt/W*30,q=sh(s),u=(k*.61803398875)%1;return u<q[0]?0:u<q[0]+q[1]?1:2};
return {frame(a){const k=a<1?2.15:a<1.35?1.82:a<1.7?1.4:a<2?1.12:.97;cam.position.set(-6.6*k,9.4*k,17.6*k);cam.lookAt(-.8,1.35,.25)},
draw(t,p){const w=p*W,s=p*30,q=sh(s),dn=ss(12,13.6,s)*(1-ss(23.6,25.4,s));R.forEach((r,i)=>{const L=i===2?1:q[i]/.94*8;r.draw(i===2?.05:Math.min(1,q[i]/.94)*.95,L,i===1?dn:0)});
let j=0;const A=1.05,g=.25,k0=Math.floor(w/dt);for(let n=0;n<NB/2-2;n++){const k=k0-n,age=w-k*dt,m=((k%N)+N)%N;if(age<A){const u=age/A;inn.at(u,v);B.put(j++,v,ss(0,.15,u)*(1-ss(.88,1,u)))}else if(age>A+g){const i=dest(m),u=(age-A-g)/(rt[i].L/4.1);if(u<1){rt[i].at(u,v);B.put(j++,v,ss(0,.1,u)*(1-ss(.92,1,u)))}}}
while(j<NB)B.put(j++,v.set(0,-9,0),0);B.done()},
anchors(){return R.map(r=>[4.6,r.H+.42,r.G.position.z]).concat([[-1.9,0,2.15],[-7.2,0,1.35]])}}},
/* one server, seen through: shell, cards, fans, cables */
xray(X){const {S,cam,C}=X,G=new T.Group();X.sc.add(G);X.floor.visible=false;
const m=(w,p,lo)=>new T.ShaderMaterial({transparent:true,depthWrite:false,side:T.DoubleSide,uniforms:{a:{value:C(S.g[0])},b:{value:C(S.g[2])},d:{value:C(S.dark)},w:{value:w},p:{value:p},lo:{value:lo||0}},
vertexShader:'varying vec3 n;varying vec3 v;varying float z;void main(){vec4 q=modelViewMatrix*vec4(position,1.);v=normalize(-q.xyz);z=-q.z;n=normalize(normalMatrix*normal);gl_Position=projectionMatrix*q;}',
fragmentShader:'uniform vec3 a;uniform vec3 b;uniform vec3 d;uniform float w;uniform float p;uniform float lo;varying vec3 n;varying vec3 v;varying float z;void main(){float f=1.-abs(dot(normalize(n),normalize(v)));float e=pow(f,p);vec3 c=mix(a,b,smoothstep(.0,.75,e));c=mix(c,d,smoothstep(.7,1.,e)*.8);float fog=1.-smoothstep(15.,25.,z)*.6;gl_FragColor=vec4(c,(lo+e*(1.-lo))*w*fog);\n#include <colorspace_fragment>\n}'});
const add=(g,mt,x,y,z,p)=>{const k=new T.Mesh(g,mt);k.position.set(x,y,z);(p||G).add(k);return k};
const shell=m(.62,2.1,.012),soft=m(.6,1.7,.05),core=m(.92,1.3,.1),dense=m(1,.9,.4),blade=m(.8,.8,.42);
add(slab(10,2.5,6.2,.9,.22),shell,0,0,0);add(slab(9.5,2.1,5.8,.75,.16),shell,0,0,0);add(slab(9.2,.08,5.5,.6,.02),soft,0,-.85,0);
for(let i=0;i<4;i++){const x=.2+i*1.12;add(slab(.74,1.5,4.4,.14,.05),soft,x,0,-.1);add(slab(.5,.7,1.3,.1,.04),dense,x,-.1,-.3);for(let j=0;j<13;j++)add(slab(.6,1.24,.05,.02,.012),core,x,0,-2.0+j*.31);for(let j=0;j<5;j++)add(slab(.2,.2,.2,.05,.03),dense,x,-.62,-1.7+j*.75)}
const fans=[];for(let i=0;i<3;i++){const g=new T.Group();g.position.set(-1.75,.02,-1.95+i*1.95);g.rotation.y=Math.PI/2;G.add(g);add(new T.TorusGeometry(1.0,.06,16,80),dense,0,0,-.2,g);add(new T.TorusGeometry(1.0,.06,16,80),core,0,0,.2,g);const q=new T.Group();g.add(q);add(new T.CylinderGeometry(.24,.24,.34,40),dense,0,0,0,q).rotation.x=Math.PI/2;for(let b=0;b<9;b++){const h=new T.Group();h.rotation.z=b/9*Math.PI*2;q.add(h);const bl=add(slab(.3,.05,.6,.13,.018),blade,0,.62,0,h);bl.rotation.set(Math.PI/2,.5,0)}fans.push(q)}
add(slab(1.3,1.3,2.2,.18,.06),soft,-3.7,-.1,1.3);for(let i=0;i<3;i++)add(new T.CylinderGeometry(.22,.22,1.0,32),core,-3.95+i*.02,-.1,.7+i*.6);add(slab(1.2,.3,1.8,.12,.05),core,-3.7,-.55,-1.3);add(slab(.7,.16,.7,.08,.03),dense,-3.7,-.3,-1.3);
[[1.7,.5],[1.95,.72],[2.2,.94]].forEach((c,i)=>{const crv=new T.CatmullRomCurve3([[-3.1,-.2+i*.12,1.2+i*.25],[-2.9,.8,1.9+i*.2],[-1.2,.95,2.3+i*.14],[.6+i*1.0,.98,2.35+i*.12],[.3+i*1.12,.6,1.9]].map(a=>new T.Vector3(a[0],a[1],a[2])),false,'catmullrom',.4);add(new T.TubeGeometry(crv,120,.07,14),dense,0,0,0)});
return {frame(a){const k=a<1?1.75:a<1.4?1.16:1.14;cam.position.set(-7.6*k,8.4*k,16.4*k);cam.lookAt(0,-.1,0)},draw(t){G.rotation.y=.1+Math.sin(t*.145)*.3;G.rotation.x=Math.sin(t*.105)*.05;G.position.y=Math.sin(t*.35)*.12;fans.forEach((f,i)=>{f.rotation.z=t*(.55+i*.05)})}}},
/* loose requests drift in, pass one gate, leave in three tidy lanes */
stream(X){const {add,mat,S,cam,C}=X;sd=11;const N=384,geo=slab(.94,.34,.54,.13,.06);
const m=mat('#ffffff',{roughness:.22,clearcoat:1,clearcoatRoughness:.12,transparent:true,opacity:.93});
const im=new T.InstancedMesh(geo,m,N);im.castShadow=im.receiveShadow=true;im.frustumCulled=false;X.sc.add(im);
const D=[];for(let i=0;i<N;i++)D.push({l:i%3,sy:(i/3|0)%2,sz:(i/6|0)%2,u:(Math.floor(i/12)+((i*7)%12)/12*.0)/(N/12)+(i%3)*.011,a:rnd()*6.28,r:Math.pow(rnd(),.6),q:[rnd()*6.28,rnd()*6.28,rnd()*6.28],s:.5+rnd()*.75,w:rnd()*6.28,c:rnd()});
const hole=rr(6.4,1.9,.6);const frame=slab(7.9,.7,3.3,1.15,.1,hole);frame.rotateX(Math.PI/2);frame.rotateY(Math.PI/2);
const gate=add(frame,mat(X.night?S.body:S.body,{roughness:.3}),0,1.66,0);
const o=new T.Object3D(),c0=C(S.body),c1=C(X.night?S.dim:S.dim),cg=S.g.map(C),col=new T.Color(),tmp=new T.Color();
X.key.position.set(-4,12,7);
return {frame(a){const k=a<1?1.75:a<1.4?1.18:1;cam.position.set(-8.5*k,10*k,21*k);cam.lookAt(-.6,1.2,0)},
draw(t){for(let i=0;i<N;i++){const d=D[i];let u=(d.u+t*.0065)%1;const x=mix(-17,17,u),k=ss(-7,-.9,x);
const zc=(d.l-1)*2.1+(d.sz-.5)*.66,yc=1.66+(d.sy-.5)*.44,sp=mix(1.15,.7,ss(-14,-4,x));const wob=Math.sin(x*.42+d.w)*.5;
const y0=2.5+Math.sin(d.a)*d.r*3.1*sp+wob*.5,z0=Math.min(2.6+wob,Math.cos(d.a)*d.r*6.2*sp+wob);
o.position.set(x+(1-k)*Math.sin(d.w+t*.1)*.7,mix(Math.max(.4,y0),yc,k),mix(z0,zc,k));
o.rotation.set((d.q[0]+t*.05)*(1-k),(d.q[1]+t*.04)*(1-k),(d.q[2]+t*.045)*(1-k));
const f=(i/3|0)%1;const sc=mix(d.s,1,k)*ss(0,.05,u)*ss(0,.05,1-u);o.scale.set(sc,sc,sc);o.updateMatrix();im.setMatrixAt(i,o.matrix);
col.copy(c0).lerp(c1,d.c);tmp.copy(cg[d.l]);col.lerp(tmp,ss(-.7,1.0,x)*.99);if(d.c>.72)col.lerp(cg[d.c>.93?2:d.c>.85?1:0],.9*(1-k));im.setColorAt(i,col)}
im.instanceMatrix.needsUpdate=true;im.instanceColor.needsUpdate=true}}},
/* the gateway taken apart: five plates */
stack(X){const {add,mat,S,cam,C}=X,G=new T.Group();X.sc.add(G);const w=4.6,h=.42,base=()=>mat(X.night?S.body:S.body,{roughness:.34});
const acc=()=>mat(S.g[1],{roughness:.25,clearcoat:1}),quiet=()=>mat(X.night?S.dim:S.dim,{roughness:.45});const plates=[];const sm=(a,b,c,r)=>slab(a,b,c,r||.08,.035);
for(let i=0;i<5;i++){const g=new T.Group();G.add(g);const body=add(slab(w,h,w,.62,.07),base(),0,0,0,g);const parts=[];const a=(geo,x,z,y,on)=>{const k=add(geo,quiet(),x,h/2+(y||.05),z,g);k.userData.on=on!==false;parts.push(k);return k};
if(i===0){a(new T.CylinderGeometry(.95,.95,.16,64),0,0,.07);a(new T.CylinderGeometry(.34,.34,.2,48),0,-.2,.12,false);a(sm(.26,.2,.7,.1),0,.3,.12,false)}
if(i===1)for(let j=0;j<9;j++)a(sm(.2,.14+.035*j,3.0,.09),-1.6+j*.4,0,.07+.0175*j,j<6);
if(i===2)for(let r=0;r<2;r++)for(let j=0;j<5;j++)a(sm(.52,.26,1.05,.16),-1.44+j*.72,r?.75:-.75,.13,r?j<4:j<2);
if(i===3)for(let r=0;r<5;r++)for(let j=0;j<5;j++)a(sm(.5,.16,.5,.1),-1.36+j*.68,-1.36+r*.68,.08,(r*3+j*2)%5<2);
if(i===4){a(sm(1.1,.18,.34,.16),-1.15,0,.09);[-1.1,0,1.1].forEach((z,q)=>a(sm(1.7,.18,.34,.16),.95,z,.09,q===1));a(sm(.34,.18,2.54,.16),-.32,0,.09)}
parts.forEach(k=>{k.userData.q=k.material.color.clone();k.userData.t=C(S.g[1])});plates.push({g,parts,body})}
X.floor.position.y=0;
return {plates,frame(a){const k=a<1?2.35:1.12;cam.position.set(-10.6*k,9.4*k,16.4*k);cam.lookAt(a<1?1.35:1.9,a<1?2.2:1.95,0)},
draw(t,p){const ex=ss(0,.28,p),st=Math.min(4.99,Math.max(-1,(p-.3)/.7*5));G.rotation.y=mix(-.12,.16,p);
plates.forEach((q,i)=>{const n=4-i;q.g.position.y=.25+n*(h+.03+ex*1.02);const act=Math.max(0,1-Math.abs(st-(i+.5)));const on=p<.3?0:ss(.46,.64,act);q.g.position.x=0;q.parts.forEach(k=>{k.material.color.copy(k.userData.q);if(k.userData.on)k.material.color.lerp(k.userData.t,on)})})},
anchors(){return plates.map(q=>{const v=new T.Vector3(2.3,0,1.6);q.g.localToWorld(v);return [v.x,v.y,v.z]})}}},
/* one cable in, one collar, three cables out */
cable(X){const {add,mat,S,cam,C}=X;const V=(a,b,c)=>new T.Vector3(a,b,c);X.floor.visible=false;
const main=new T.CatmullRomCurve3([V(-44,-4.6,-4),V(-25,-4.2,-4),V(-17,-1.7,-3),V(-11,3.6,-2),V(-7.2,4.6,1.5),V(-5.6,.6,2.6),V(-7.4,-2.8,.8),V(-4.2,-3.6,-1.4),V(-1.4,-.4,-1.0),V(.7,.55,0),V(2.6,.6,0)],false,'catmullrom',.5);
const outs=[[V(2.6,.9,0),V(4.2,1.0,.1),V(6.8,3.2,.6),V(10,3.5,-.6),V(17,4.7,-1.5),V(44,4.4,-2)],[V(2.6,.6,0),V(4.4,.6,0),V(7.4,.2,.9),V(11,.7,.2),V(17,-.4,0),V(40,-1.6,-1)],[V(2.6,.3,0),V(4.2,.2,-.1),V(6.6,-2.4,-.6),V(10,-2.7,.9),V(17,-4.3,.6),V(44,-4.6,0)]].map(p=>new T.CatmullRomCurve3(p,false,'catmullrom',.5));
const metal=(uni)=>{const m=new T.MeshPhysicalMaterial({color:C(X.night?'#b9bcc2':'#d5d8de').lerp(C(S.key),.3),metalness:1,roughness:.2,clearcoat:.6,clearcoatRoughness:.1,envMapIntensity:X.night?1.15:1});m.onBeforeCompile=s=>{s.uniforms.uP=uni;s.uniforms.uG={value:C(S.glow)};s.vertexShader='varying float vU;\n'+s.vertexShader.replace('#include <uv_vertex>','#include <uv_vertex>\nvU=uv.x;');s.fragmentShader='varying float vU;uniform vec3 uP;uniform vec3 uG;\n'+s.fragmentShader.replace('#include <emissivemap_fragment>','#include <emissivemap_fragment>\nfloat d=vU-uP.x;float gl=d<0.?exp(d*uP.z):exp(-d*uP.z*5.);totalEmissiveRadiance+=uG*gl*uP.y;')};return m};
const u0={value:V(-1,0,14)},ol=outs.map(c=>16/c.getLength()),us=outs.map((c,j)=>({value:V(-1,0,9/ol[j])}));
const M=add(new T.TubeGeometry(main,420,.4,40),metal(u0));const O=outs.map((c,i)=>add(new T.TubeGeometry(c,220,.21,28),metal(us[i])));
const col=add(new T.LatheGeometry([[.42,-.95],[.8,-.95],[.92,-.86],[.95,-.72],[.95,.72],[.92,.86],[.8,.95],[.0,.95]].map(a=>new T.Vector2(a[0],a[1])),72),mat(X.night?S.body:S.body,{roughness:.4}),2.7,.6,0);col.rotation.z=-Math.PI/2;
return {frame(a){const k=a<1?2.5:1;cam.position.set(0,.4,25*k);cam.lookAt(0,.4,0)},
draw(t){X.sc.rotation.y=Math.sin(t*.12)*.07;X.sc.rotation.x=Math.sin(t*.09)*.03;const L=7.2,k=t/L,q=k%1,i=Math.floor(k);const f=q/.6;u0.value.x=mix(.3,1.2,f);u0.value.y=f<1.3?1.9:0;us.forEach((u,j)=>{const g=(q-.55)/.45,on=(i*2+1)%3===j;u.value.x=mix(-.05,1.4,g)*ol[j];u.value.y=on&&g>0?1.9*(1-ss(.75,1,g)):0})}}},
/* three servers; one stops, its share moves over */
towers(X){const {add,mat,S,cam,C}=X;const n=11,h=.4,w=2.5;const tw=[-4,0,4].map((x,j)=>{const g=new T.Group();g.position.x=x;X.sc.add(g);const sl=[],se=[];for(let i=0;i<n;i++){sl.push(add(slab(w,h,w,.42,.06),mat(X.night?S.body:S.body,{roughness:.36}),0,0,0,g));if(i<n-1){const m=mat(X.night?S.dim:S.dim,{roughness:.5});m.emissive=C(S.glow);m.emissiveIntensity=0;const k=add(slab(w-.22,.1,w-.22,.34,.02),m,0,0,0,g);k.castShadow=false;k.userData.b=m.color.clone();se.push(k)}}return {g,sl,se,lv:0,dn:0}});
return {tw,frame(a){const k=a<1?2.75:a<1.4?1.45:1.27;cam.position.set(-8.4*k,7.6*k,17.6*k);cam.lookAt(0,2.55,0)},
draw(t,p){const s=p*30,down=ss(11.6,13,s)*(1-ss(23.6,25,s)),share=ss(12,13.4,s)*(1-ss(25,26.6,s));const L=[5+4.6*share,5*(1-ss(11.8,12.8,s))+5*ss(25,26.6,s),1];
tw.forEach((q,j)=>{const d=j===1?down:0,gap=mix(.15,.02,d);q.sl.forEach((k,i)=>{k.position.y=h/2+i*(h+gap);k.material.color.copy(C(X.night?S.body:S.body)).lerp(C(X.night?S.main:S.dim),d*.8)});q.se.forEach((k,i)=>{k.position.y=h+i*(h+gap)+gap/2;const on=Math.max(0,Math.min(1,L[j]-i));k.material.color.copy(k.userData.b).lerp(C(S.glow),on);k.material.emissiveIntensity=on*(X.night?1.2:.35);k.visible=gap>.05||on>0})})},
anchors(){return tw.map(q=>[q.g.position.x,q.sl[n-1].position.y+h/2+.3,-1.1])}}},
/* a field of servers as the light goes down */
dusk(X){const {add,mat,S,cam,C}=X;sd=5;const nx=22,nz=15,N=nx*nz,geo=slab(1.0,3,1.0,.2,.07);const im=new T.InstancedMesh(geo,mat(S.body,{roughness:.45}),N);im.castShadow=im.receiveShadow=true;im.frustumCulled=false;X.sc.add(im);
const lg=new T.InstancedMesh(slab(.5,.05,.5,.12,.01),new T.MeshBasicMaterial({color:C(S.glow),toneMapped:false}),N);lg.frustumCulled=false;X.sc.add(lg);const D=[];for(let i=0;i<N;i++)D.push([rnd(),rnd(),rnd()*6.28]);const o=new T.Object3D(),day=C(S.main),ngt=C(S.brk),b=C(S.body),bk=C(S.dark);X.floor.visible=false;X.ground=add(new T.PlaneGeometry(200,200),mat(S.main,{roughness:1,clearcoat:0}),0,-1.6,0);X.ground.rotation.x=-Math.PI/2;
X.sc.fog=new T.Fog(day.clone(),20,44);const env=X.sc.environment;
return {frame(a){const k=a<1?1.25:1;cam.position.set(-9*k,8.4*k,19*k);cam.lookAt(1,-.6,0)},
draw(t,p){for(let i=0;i<N;i++){const x=(i%nx-(nx-1)/2)*1.42,z=((i/nx|0)-(nz-1)/2)*1.42-3,y=Math.sin(x*.34+1)*.42+Math.cos(z*.42)*.4+D[i][0]*.35+Math.sin(t*.25+D[i][2])*.03;o.position.set(x,y-1.7,z);o.scale.set(1,1,1);o.updateMatrix();im.setMatrixAt(i,o.matrix);const dl=.46+.3*(.5-x/32)+D[i][0]*.09,on=D[i][1]>.8?ss(dl,dl+.1,p):0;o.position.y=y-.185;o.scale.setScalar(Math.max(.001,on));o.updateMatrix();lg.setMatrixAt(i,o.matrix)}
im.instanceMatrix.needsUpdate=lg.instanceMatrix.needsUpdate=true;const a=mix(.62,.08,ss(0,.75,p));X.key.position.set(-13*Math.cos(a),15*Math.sin(a)+.6,5);X.key.intensity=mix(2.4,0,ss(.45,.85,p));const n=ss(.25,.95,p),md=C(S.g[0]),oc=C(S.g[2]),tw=(o,a,c)=>n<.4?o.copy(a).lerp(md,n/.4):n<.72?o.copy(md).lerp(oc,(n-.4)/.32):o.copy(oc).lerp(c,(n-.72)/.28);tw(im.material.color,b,bk);im.material.envMapIntensity=mix(.75,.22,n);tw(X.ground.material.color,day,ngt);X.ground.material.envMapIntensity=mix(.75,.15,n);tw(X.sc.fog.color,day,ngt);X.sc.background=X.sc.fog.color}}}
};
window.IR3D={mount};
})();
