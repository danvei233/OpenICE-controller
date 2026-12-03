const paths = {
  host: ["M5 4h14a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Zm0 9h14a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2Z", "M7 7.5h.01M7 16.5h.01"],
  monitor: ["M3 5h18v12H3zM8 21h8m-4-4v4"],
  cpu: ["M7 7h10v10H7zM9 1v4m6-4v4M9 19v4m6-4v4M1 9h4m-4 6h4m14-6h4m-4 6h4"],
  ram: ["M3 7h18v10H3zm3 3v4m4-4v4m4-4v4m4-4v4M6 17v3m6-3v3m6-3v3"],
  disk: ["M3 5h18l2 11v3H1v-3L3 5zm-2 11h22m-5 1.5h.01"],
  play: ["m8 5 12 7-12 7z"],
  pause: ["M9 5H6v14h3zm9 0h-3v14h3z"],
  stop: ["M5 5h14v14H5z"],
  power: ["M12 2v9m6.4-5.4a9 9 0 1 1-12.8 0"],
  refresh: ["M20 7v5h-5M4 17v-5h5m-2.9-4a7 7 0 0 1 11.8-2L20 9M4 15l2.1 3A7 7 0 0 0 18 16"],
  arrow: ["M5 12h14m-6-6 6 6-6 6"],
  search: ["M15.5 15.5 21 21m-3.5-10.5a7 7 0 1 1-14 0 7 7 0 0 1 14 0Z"],
  activity: ["M2 12h4l3-7 5 14 3-7h5"],
};
export const states = { running: "运行中", paused: "已暂停", off: "已关机" };
export const actions = {
  start: ["启动", "play"], shutdown: ["关机", "power"], restart: ["重启", "refresh"],
  pause: ["暂停", "pause"], resume: ["恢复", "play"], power_off: ["强制关闭", "stop"],
};
export const available = { running: ["shutdown", "restart", "pause", "power_off"], paused: ["resume", "power_off"], off: ["start"] };
export const number = new Intl.NumberFormat("zh-CN");

export function node(tag, attrs = {}, ...children) {
  const out = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs)) if (value != null) out.setAttribute(key, value);
  out.append(...children.flat().filter(child => child != null).map(child => child instanceof Node ? child : String(child)));
  return out;
}
export function icon(name, size = 18) {
  const ns = "http://www.w3.org/2000/svg", svg = document.createElementNS(ns, "svg");
  for (const [k,v] of Object.entries({width:size,height:size,viewBox:"0 0 24 24",fill:"none",stroke:"currentColor","stroke-width":"1.65","stroke-linecap":"round","stroke-linejoin":"round","aria-hidden":"true"})) svg.setAttribute(k,v);
  for (const d of paths[name] ?? []) {
    const path = document.createElementNS(ns,"path"); path.setAttribute("d",d); svg.append(path);
  }
  return svg;
}
export function button(label, glyph, action, style = "", ariaLabel) {
  const out = node("button",{type:"button",class:"hv-button "+style,"aria-label":ariaLabel},glyph&&icon(glyph,15),label);
  out.addEventListener("click",action);
  return out;
}
export function status(state) {
  return node("span",{class:"hv-status", "data-vm-state":state},node("span",{class:"hv-dot"}),states[state]??state);
}
export function time(value) {
  return value ? new Intl.DateTimeFormat("zh-CN",{month:"2-digit",day:"2-digit",hour:"2-digit",minute:"2-digit"}).format(new Date(value)) : "—";
}
export function section(label, glyph, ...content) {
  return node("section",{class:"hv-card"},
    node("header",{class:"hv-card-title"},icon(glyph,17),node("h2",{},label)),...content);
}
export function shell(root, title, caption, controls) {
  const body = node("div",{class:"hv-content"});
  const banner = node("header",{class:"hv-hero"},
    node("div",{},node("div",{class:"hv-kicker"},icon("host",15)," HYPER-V LAB ", node("span",{},"/")," HV-LAB-01"),node("h1",{},title),node("p",{},caption)),
    node("div",{class:"hv-toolbar"},node("span",{class:"hv-demo",title:"使用示例虚拟机数据"},node("span",{class:"hv-dot"}),"模拟环境"),...controls));
  root.classList.add("hv-shell");
  root.append(banner,body);
  return body;
}
export async function loadSkin() {
  const href = new URL("./hyperv.css", import.meta.url).href;
  if (Array.from(document.styleSheets).some(sheet=>sheet.href===href)) return;
  await new Promise((resolve, reject)=>{
    const link = node("link",{rel:"stylesheet",href});
    link.onload=resolve;
    link.onerror=()=>reject(new Error("Hyper-V 页面样式加载失败"));
    document.head.append(link);
  });
}
export const totals = list => ({
  running:list.filter(vm=>vm.state==="running").length,
  paused:list.filter(vm=>vm.state==="paused").length,
  off:list.filter(vm=>vm.state==="off").length,
  memory:list.reduce((n,vm)=>n+(vm.state==="off"?0:vm.memory_gib),0),
  disk:list.reduce((n,vm)=>n+vm.disk_gib,0),
  cpu:Math.min(100,Math.round(list.reduce((n,vm)=>n+(vm.state==="running"?vm.cpu_percent*vm.vcpu:0),0)/32)),
});
