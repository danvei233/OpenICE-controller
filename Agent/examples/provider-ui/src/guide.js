import { actions, available, button, icon, loadSkin, node, section, shell, status, time, totals } from "./lab-ui.js";

const filterOptions = [["all","全部状态"],["running","运行中"],["paused","已暂停"],["off","已关机"]];
const pendingLabels = { start:"正在启动",shutdown:"正在关机",pause:"正在暂停",resume:"正在恢复",restart:"正在重启",power_off:"正在关闭" };
const wait = ms => new Promise(resolve=>setTimeout(resolve,ms));

export async function mount(root, { call, navigate }) {
  await loadSkin();
  const refresh = button("刷新列表","refresh",()=>load(),"ghost");
  const body = shell(root,"虚拟机管理","选择一台虚拟机，查看分配资源并执行模拟电源操作。",[
    refresh,button("主机概览","host",()=>navigate("home"),"ghost"),
  ]);
  const summary = node("div",{class:"hv-summary","aria-label":"虚拟机状态汇总"});
  const search = node("input",{type:"search",placeholder:"搜索虚拟机","aria-label":"搜索虚拟机"});
  const filter = node("select",{"aria-label":"按状态筛选"},...filterOptions.map(([value,label])=>node("option",{value},label)));
  const toolbar = node("div",{class:"hv-controls"},node("label",{class:"hv-search"},icon("search",15),search),filter);
  const rows = node("tbody"), footer = node("footer",{class:"hv-card-footer hv-list-footer"});
  const columns = ["虚拟机","状态","vCPU","内存","操作"];
  const table = node("table",{"aria-label":"虚拟机列表"},
    node("thead",{},node("tr",{},...columns.map(label=>node("th",{scope:"col"},label)))),rows);
  const list = section("虚拟机列表","monitor",toolbar,node("div",{class:"hv-table-scroll"},table),footer);
  const detailBody = node("div",{class:"hv-detail-body"});
  const details = section("虚拟机详情","monitor",detailBody);
  const notice = node("div",{class:"hv-notice",role:"status","aria-live":"polite"});
  body.append(summary,notice,node("div",{class:"hv-manager-grid"},list,details));

  let vms=[], selected="", busy=false, pending="";
  function filtered() {
    const needle=search.value.trim().toLowerCase();
    return vms.filter(vm=>(filter.value==="all"||vm.state===filter.value)&&
      (vm.name+" "+vm.os).toLowerCase().includes(needle));
  }
  function select(id) { if(selected===id)return; selected=id; render(); }
  function powerButton(vm, op, compact=false) {
    const [label,glyph]=actions[op];
    const style=op==="start"||op==="resume"?"primary":op==="power_off"||op==="shutdown"?"danger":"ghost";
    const control = button(label,glyph,e=>{e.stopPropagation();void power(vm,op);},compact?"row-action "+style:style,label+" "+vm.name);
    control.disabled=busy||!!pending;
    return control;
  }
  function render() {
    const tally=totals(vms);
    summary.replaceChildren(
      node("span",{class:"hv-total"},node("strong",{},vms.length)," 台虚拟机"),
      ...[["running",tally.running],["paused",tally.paused],["off",tally.off]].map(([state,count])=>node("span",{},status(state),node("strong",{},count))));
    const visible=filtered();
    if(!visible.some(vm=>vm.id===selected)) selected=visible[0]?.id??"";
    rows.replaceChildren(...visible.map(vm=>{
      const current=vm.id===selected, processing=vm.id===pending;
      const name=button("",undefined,()=>select(vm.id),"vm-name","查看 "+vm.name);
      name.append(node("span",{class:"hv-glyph"},icon("monitor",16)),
        node("span",{},node("strong",{},vm.name),node("small",{},vm.os)));
      name.setAttribute("aria-pressed",String(current));
      const tr=node("tr",{"data-selected":current,"aria-busy":processing},
        node("td",{},name),node("td",{},processing?node("span",{class:"hv-busy"},node("i",{class:"hv-spinner"}),"处理中"):status(vm.state)),
        node("td",{},vm.vcpu+" 核"),node("td",{},vm.memory_gib+" GiB"),
        node("td",{},powerButton(vm,available[vm.state][0],true)));
      tr.addEventListener("click",()=>select(vm.id));
      return tr;
    }));
    if(!visible.length)rows.append(node("tr",{},node("td",{colspan:"5",class:"hv-empty"},busy?"正在读取虚拟机…":"没有匹配的虚拟机。")));
    footer.textContent=`显示 ${visible.length} / ${vms.length} 台虚拟机`;

    const vm=vms.find(item=>item.id===selected);
    detailBody.replaceChildren(vm?node("div",{class:"hv-detail-animate"},
      node("div",{class:"hv-detail-hero"},node("span",{class:"hv-glyph"},icon("monitor",22)),node("div",{},node("h3",{},vm.name),node("p",{},vm.os)),status(vm.state)),
      node("dl",{class:"hv-facts"},
        ...[["虚拟处理器",vm.vcpu+" 核"],["分配内存",vm.memory_gib+" GiB"],["虚拟磁盘",vm.disk_gib+" GiB"],["CPU 使用率",vm.state==="running"?vm.cpu_percent+"%":"—"],["最近操作",(actions[vm.last_action]?.[0]??"—")+(vm.last_action_at?" · "+time(vm.last_action_at):"")]].map(([key,value])=>node("div",{},node("dt",{},key),node("dd",{},value)))),
      node("div",{class:"hv-detail-actions","aria-label":"电源操作"},...available[vm.state].map(op=>powerButton(vm,op))),
    ):node("p",{class:"hv-empty"},"选择一台虚拟机查看详情。"));
  }
  async function load() {
    if(busy||pending)return;
    busy=true; refresh.disabled=true; render();
    notice.textContent="正在刷新虚拟机列表…"; notice.dataset.error="false";
    try { vms=await call("list_vms"); notice.textContent=""; }
    catch(err){ notice.textContent=err.message;notice.dataset.error="true"; }
    finally {busy=false;refresh.disabled=false;render();}
  }
  async function power(vm, op) {
    if(busy||pending)return;
    pending=vm.id; selected=vm.id; refresh.disabled=true;
    notice.dataset.error="false";
    notice.textContent=pendingLabels[op]+" "+vm.name+"…";
    render();
    try {
      const [updated]=await Promise.all([call("power_vm",{id:vm.id,action:op}),wait(matchMedia("(prefers-reduced-motion: reduce)").matches?0:220)]);
      vms=updated; notice.textContent=vm.name+"："+actions[op][0]+"完成";
    } catch(err) {
      notice.dataset.error="true"; notice.textContent=err.message;
      try{vms=await call("list_vms");}catch{ /* The next refresh can recover. */ }
    } finally {
      pending=""; refresh.disabled=false; render();
      detailBody.querySelector("button:not(:disabled)")?.focus({preventScroll:true});
    }
  }
  search.addEventListener("input",render);
  filter.addEventListener("change",render);
  await load();
}
