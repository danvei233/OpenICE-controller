import { useState } from 'react';
import { Activity, ArrowRight, ArrowUpRight, CircleCheck, CircleMinus, Clock3, FolderTree, Server, ShieldCheck } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { NativeSelect } from '@/components/ui/native-select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { contains, formatTime, segment, useResource, type Agent, type Audit, type Task } from './api';
import { groupName, type Fleet } from './inventory';
import { DateCell, Empty, Loading, PageHeading, Panel, Problem, Refresh, SearchBox, Status, isOnline, isIssue } from './ui';

const actionNames:Record<string,string>={
  'plugin.state':'调整插件状态','plugin.route':'调整 HTTP 路由','plugin.config':'保存插件配置',
  'plugins.rescan':'重扫插件目录','plugins.state':'调整插件状态','vm.power':'虚拟机电源操作',
  'controller.plugin.state':'调整本地插件状态','controller.plugin.rescan':'重扫本地插件目录',
  'agent.create':'添加节点','agent.add':'添加节点','agent.edit':'编辑节点','agent.update':'编辑节点','agent.remove':'移除节点','agent.delete':'移除节点',
  'agent.test':'测试连接','agent.sync':'同步节点','group.add':'新建分组','group.create':'新建分组','group.update':'编辑分组','group.delete':'删除分组',
  'session.create':'登录 Controller','session.delete':'退出 Controller',
};
const actionName=(kind:string)=>actionNames[kind]??kind;
const runningTask=(status:string)=>['queued','running','pending','accepted'].includes(status);
const newest=<T,>(rows:T[],field:(row:T)=>string)=>[...rows].sort((a,b)=>field(b).localeCompare(field(a)));

export function Overview({agents,groups,pending,error,groupError,reload}:Fleet) {
  const tasks=useResource<Task[]>('tasks',8000);
  const online=agents.filter(a=>isOnline(a.status)).length;
  const issues=agents.filter(a=>isIssue(a.status)).length;
  const awaiting=agents.length-online-issues;
  const jobs=tasks.data??[];
  const summaries=[
    {title:'受管节点', count:agents.length, icon:Server, note:`${groups.length} 个自定义分组`,tone:'neutral'},
    {title:'在线节点', count:online, icon:CircleCheck,note:agents.length?`${Math.round(online/agents.length*100)}% 节点在线`:'等待接入节点',tone:'good'},
    {title:'连接异常', count:issues, icon:CircleMinus,note:awaiting?`${awaiting} 台等待检查`:'已覆盖所有受管节点',tone:'danger'},
    {title:'进行中任务', count:jobs.filter(t=>runningTask(t.status)).length, icon:Activity,note:'排队与执行中的操作',tone:'info'},
  ];
  return <>
    <PageHeading title="运行总览" description="集中查看 Agent 节点的连接状态与最近运维活动。" actions={<><Refresh pending={pending||tasks.pending} onClick={()=>{reload();tasks.reload();}}/><Button asChild><a href="#/nodes">管理节点<ArrowRight/></a></Button></>}/>
    {error!==undefined&&<Problem error={error} retry={reload}/>}{groupError!==undefined&&<Problem error={groupError} retry={reload}/>}
    <div className="metrics" aria-label="运行指标">{summaries.map(({title,count,icon:Icon,note,tone},i)=><section key={title} className="metric"><div className="metric-top"><h2>{title}</h2><span className={`metric-icon metric-${tone}`}><Icon size={17}/></span></div><strong>{(i===3 ? tasks.pending&&!tasks.data : pending&&!agents.length) ? '—':count}</strong><p>{note}</p></section>)}</div>
    <div className="overview-grid">
      <Panel title="节点概况" description="最近建立连接的 Agent 节点" actions={<Button variant="ghost" size="sm" asChild><a href="#/nodes">查看清单<ArrowUpRight/></a></Button>}>
        {pending&&!agents.length?<Loading/>:agents.length?<Table><TableHeader><TableRow><TableHead>节点</TableHead><TableHead>连接状态</TableHead><TableHead>最近连接</TableHead></TableRow></TableHeader><TableBody>{newest(agents,a=>a.last_seen??'').slice(0,6).map(a=><TableRow key={a.id}><TableCell><div className="stack-inline"><span className="entity-icon"><Server size={15}/></span><div><a className="entity-title" href={`#/nodes/${segment(a.id)}`}>{a.name}</a><div className="cell-note">{groupName(groups,a.group_id)}</div></div></div></TableCell><TableCell><Status value={a.status}/></TableCell><TableCell className="time"><DateCell raw={a.last_seen} text={formatTime(a.last_seen)}/></TableCell></TableRow>)}</TableBody></Table>:<Empty title="尚未接入节点" detail="在节点清单中添加 Agent，开始集中监控和维护。" action={<Button asChild variant="outline" size="sm"><a href="#/nodes">打开节点清单<ArrowRight/></a></Button>}/>}
      </Panel>
      <Panel title="最近任务" description="插件、路由和模拟虚拟机操作" actions={<Button variant="ghost" size="sm" asChild><a href="#/activity/tasks">查看任务<ArrowUpRight/></a></Button>}>
        {tasks.error!==undefined&&<Problem error={tasks.error} retry={tasks.reload}/>}
        {tasks.pending&&!tasks.data?<Loading/>:jobs.length?<div className="task-mini">{newest(jobs,t=>t.created_at).slice(0,5).map(t=><a key={t.id} href={`#/activity/tasks?task=${segment(t.id)}`}><span className="entity-icon"><Clock3 size={15}/></span><span className="min-w-0"><strong>{actionName(t.kind)}</strong><small>{agents.find(a=>a.id===t.agent_id)?.name||t.target||'Controller'} · {formatTime(t.updated_at)}</small></span><Status value={t.status}/></a>)}</div>:<Empty title="暂无运维任务" detail="提交节点操作后，可在这里查看执行进度。"/>}
      </Panel>
    </div>
    <div className="overview-footer"><span><FolderTree size={15}/>节点按分组集中管理</span><span><ShieldCheck size={15}/>变更操作保留审计记录</span></div>
  </>;
}

function Tasks({agents,selected}:{agents:Agent[];selected?:string|null}) {
  const resource=useResource<Task|Task[]>(selected?`tasks/${segment(selected)}`:'tasks',4000);
  const [query,setQuery]=useState(''),[status,setStatus]=useState('all');
  const nodes=new Map(agents.map(a=>[a.id,a.name]));
  const all=newest(Array.isArray(resource.data)?resource.data:resource.data?[resource.data]:[],t=>t.created_at), rows=all.filter(t=>(status==='all'||(status==='progress'?runningTask(t.status):status===t.status))&&contains(query,actionName(t.kind),t.kind,t.id,t.agent_id,t.target,t.error,t.agent_id?nodes.get(t.agent_id):undefined));
  return <Panel title="操作任务" description={`${all.length} 条任务记录 · 自动刷新`} actions={<Refresh onClick={resource.reload} pending={resource.pending}/>}>
    <div className="filters"><SearchBox label="搜索任务、节点或操作" value={query} onChange={setQuery}/><NativeSelect aria-label="筛选任务状态" value={status} onChange={e=>setStatus(e.target.value)}><option value="all">全部状态</option><option value="progress">进行中</option><option value="succeeded">已完成</option><option value="failed">执行失败</option><option value="unknown">结果待确认</option></NativeSelect>{selected&&<Button variant="secondary" size="sm" asChild><a href="#/activity/tasks">显示所有任务</a></Button>}</div>
    {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&!resource.data?<Loading/>:rows.length?<Table><TableHeader><TableRow><TableHead>任务 / 操作</TableHead><TableHead>节点 / 目标</TableHead><TableHead>执行状态</TableHead><TableHead>提交时间</TableHead><TableHead>更新时间</TableHead></TableRow></TableHeader><TableBody>{rows.map(t=><TableRow key={t.id}><TableCell><strong>{actionName(t.kind)}</strong><div className="cell-note code">{t.id}</div></TableCell><TableCell>{t.agent_id?(nodes.get(t.agent_id)?<a href={`#/nodes/${segment(t.agent_id)}`} className="entity-title">{nodes.get(t.agent_id)}</a>:<code>{t.agent_id}</code>):'Controller'}{t.target&&<div className="cell-note code">{t.target}</div>}</TableCell><TableCell><Status value={t.status==='unknown'?'task_unknown':t.status}/>{t.error&&<div className="cell-note wrap-note error-text">{t.error}</div>}</TableCell><TableCell className="time"><DateCell raw={t.created_at} text={formatTime(t.created_at)}/></TableCell><TableCell className="time"><DateCell raw={t.updated_at} text={formatTime(t.updated_at)}/></TableCell></TableRow>)}</TableBody></Table>:<Empty title={query||selected||status!=='all'?'未找到此任务':'暂无操作任务'} detail="提交插件、路由或模拟虚拟机操作后，任务会显示在这里。"/>}
  </Panel>;
}

function AuditLog({agents}:{agents:Agent[]}) {
  const resource=useResource<Audit[]>('audit',10000);
  const [query,setQuery]=useState('');
  const nodes=new Map(agents.map(a=>[a.id,a.name]));
  function targetText(target:string) {
    const cut=target.indexOf('/'), id=cut<0?target:target.slice(0,cut), name=nodes.get(id);
    return name?`${name}${cut<0?'':target.slice(cut)}`:target;
  }
  const rows=newest(resource.data??[],a=>a.time).filter(a=>contains(query,a.action,actionName(a.action),a.target,targetText(a.target||''),a.actor,a.outcome));
  return <Panel title="审计记录" description="查看 Controller 记录的管理操作及其结果。" actions={<Refresh onClick={resource.reload} pending={resource.pending}/>}>
    <div className="filters"><SearchBox label="搜索操作、对象或操作者" value={query} onChange={setQuery}/></div>
    {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&!resource.data?<Loading/>:rows.length?<Table><TableHeader><TableRow><TableHead>发生时间</TableHead><TableHead>操作</TableHead><TableHead>目标</TableHead><TableHead>操作者</TableHead><TableHead>结果</TableHead></TableRow></TableHeader><TableBody>{rows.map(a=><TableRow key={a.id}><TableCell className="time"><DateCell raw={a.time} text={formatTime(a.time)}/></TableCell><TableCell><strong>{actionName(a.action)}</strong></TableCell><TableCell className="audit-target">{targetText(a.target||'')||'—'}</TableCell><TableCell>{a.actor||'—'}</TableCell><TableCell><Status value={a.outcome}/></TableCell></TableRow>)}</TableBody></Table>:<Empty title={query?'无匹配记录':'暂无审计记录'}/>}
  </Panel>;
}

export function ActivityPage({agents,tab,selected}:{agents:Agent[];tab:string;selected?:string|null}) {
  return <><PageHeading title="任务与审计" description="追踪远程运维操作的执行结果，复查 Controller 上的管理活动。"/><Tabs value={tab} onValueChange={v=>{location.hash=`/activity/${v}`;}}><TabsList aria-label="活动类型"><TabsTrigger value="tasks"><Activity/>操作任务</TabsTrigger><TabsTrigger value="audit"><ShieldCheck/>审计记录</TabsTrigger></TabsList><TabsContent value="tasks"><Tasks key={selected||'all'} agents={agents} selected={selected}/></TabsContent><TabsContent value="audit"><AuditLog agents={agents}/></TabsContent></Tabs></>;
}
