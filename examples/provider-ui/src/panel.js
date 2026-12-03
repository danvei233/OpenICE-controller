import { actions, button, icon, loadSkin, node, number, section, shell, status, time, totals } from "./lab-ui.js";

function metric(label, value, unit, detail, glyph) {
  return node("article",{class:"hv-card hv-metric"},
    node("div",{class:"hv-cap"},node("span",{class:"hv-glyph"},icon(glyph,16)),label),
    node("div",{class:"hv-value"},value,unit&&node("small",{},unit)),
    node("p",{},detail));
}
function resource(label, current, total, unit, tone) {
  const progress = node("progress",{max:total,value:current,"aria-label":label,"data-tone":tone});
  return node("div",{class:"hv-resource"},node("div",{},node("span",{},label),node("strong",{},number.format(current)+(unit==="%"?"%":" / "+number.format(total)+" "+unit))),progress);
}
function dashboard(vms, navigate) {
  const data = totals(vms);
  const metrics = node("div",{class:"hv-metrics"},
    metric("虚拟机",vms.length,"台",`${data.off} 台关机 · ${data.paused} 台暂停`,"monitor"),
    metric("运行中",data.running,"台","正在运行的来宾系统","activity"),
    metric("已分配内存",data.memory,"GiB","主机总内存 128 GiB","ram"),
    metric("存储分配",data.disk,"GiB","本地虚拟磁盘容量","disk"));
  const host = section("主机信息","host",node("dl",{class:"hv-facts"},
    ...[["主机名称","HV-LAB-01"],["虚拟化平台","Microsoft Hyper-V"],["宿主系统","Windows Server 2025"],["逻辑处理器","32 核"],["物理内存","128 GiB"],["虚拟交换机","2 个"]].map(([key,value])=>node("div",{},node("dt",{},key),node("dd",{},value)))));
  const usage = section("资源使用情况","cpu",node("div",{class:"hv-resources"},
    resource("CPU 使用率",data.cpu,100,"%","cpu"),resource("已分配内存",data.memory,128,"GiB","memory"),resource("磁盘分配",data.disk,2048,"GiB","disk")),
    node("p",{class:"hv-card-note"},icon("activity",14),"根据当前虚拟机状态计算的模拟快照"));
  const recent = node("ul",{class:"hv-activity"},
    ...vms.filter(vm=>vm.last_action_at).sort((a,b)=>b.last_action_at.localeCompare(a.last_action_at)).slice(0,3).map(vm=>
      node("li",{},node("span",{class:"hv-glyph"},icon(actions[vm.last_action]?.[1]??"monitor",15)),
        node("div",{},node("strong",{},vm.name),node("small",{},(actions[vm.last_action]?.[0]??"状态更新")+" · "+time(vm.last_action_at))),status(vm.state))));
  const activity = section("最近活动","activity",recent,
    node("footer",{class:"hv-card-footer"},button("查看虚拟机","arrow",()=>navigate("guide"),"ghost")));
  const grid = node("div",{class:"hv-overview-grid"},usage,host,activity);
  activity.classList.add("hv-wide");
  return [metrics,grid];
}

export async function mount(root, { call, navigate }) {
  await loadSkin();
  const refresh = button("刷新数据","refresh",()=>load(),"ghost");
  const body = shell(root,"主机概览","查看 Hyper-V 模拟主机、资源分配和最近的虚拟机活动。",[
    refresh,button("管理虚拟机","arrow",()=>navigate("guide"),"primary"),
  ]);
  const notice = node("p",{class:"hv-notice",role:"status"});
  const data = node("div",{class:"hv-dashboard"});
  body.append(notice,data);
  async function load() {
    refresh.disabled=true;
    notice.textContent=data.childElementCount?"正在刷新…":"正在读取虚拟机和资源状态…";
    try { data.replaceChildren(...dashboard(await call("list_vms"),navigate)); notice.textContent=""; }
    catch (err) { notice.textContent=err.message; }
    finally { refresh.disabled=false; }
  }
  await load();
}
