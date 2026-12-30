package main

// The animated tunnel that both benchmarks draw.
const scene = `
cbuffer Animation : register(b0) { float4 timing; };
struct V { float4 pos:SV_Position; float3 uv:TEXCOORD0; };
V vs(uint id:SV_VertexID){
 uint i=id%3;
 float2 q=float2((i<<1)&2,i&2);
 V v; v.pos=float4(q*float2(2,-2)+float2(-1,1),0,1);
 v.uv=float3((q-0.5)*float2(1.77778,1),timing.x);
 return v;
}
float4 ps(V v):SV_Target {
 float t=v.uv.z;
 float3 ray=normalize(float3(v.uv.xy,1.1));
 float3 origin=float3(0.28*sin(t),0.18*cos(t*1.3),t*1.8);
 float z=0.1;
 float3 col=0;
 [loop] for(int j=0;j<56;j++){
  float3 p=origin+ray*z;
  float2 q=abs(p.xy);
  float2 cell=frac(float2(p.x+p.y,p.z)*1.25)-0.5;
  float grid=smoothstep(0.45,0.49,max(abs(cell.x),abs(cell.y)));
  float d=1.1-max(q.x,q.y)-0.04*grid;
  float band=0.5+0.5*cos(p.z*2.5-t);
  float3 tint=lerp(float3(0.04,0.68,1),float3(1,0.26,0.09),band);
  col+=tint*(0.0015/(abs(d)+0.04))*exp(-0.1*z);
  if(d<0.003){col+=tint*(0.1+grid)*exp(-0.12*z);break;}
  z+=max(0.002,d*0.62);
 }
 return float4(pow(saturate(col),0.72),1);
}`
