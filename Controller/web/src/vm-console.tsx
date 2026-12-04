import { useEffect, useId, useMemo, useState } from 'react';
import { ArrowLeft, Check, Copy, Cpu, ExternalLink, HardDrive, Link2, MemoryStick, Monitor, Pause, Play, Power, RotateCcw, ShieldCheck, Timer } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Switch } from '@/components/ui/switch';
import { APIError, agentPath, api, consoleClient, formatTime, segment, useResource, type APIClient, type Agent, type VM } from './api';
import { JobNotice, powerActions, useJobs } from './catalogs';
import { DateCell, Empty, FormSheet, Loading, Panel, Problem, Refresh, Status } from './ui';
import './vm-console.css';

type Snapshot={vm:VM;power_actions:string[];provider:string;expires_at?:string};
type ConsoleLink={id:string;power:boolean;expires_at:string};
const icons={start:Power,shutdown:Power,power_off:Power,pause:Pause,resume:Play,restart:RotateCcw};

export function AdminVMConsole({agent,vmId,onName}:{agent:Agent;vmId:string;onName:(name:string)=>void}) {
  const path=agentPath(agent.id,`vms/${segment(vmId)}`);
  return <><a href={`#/nodes/${segment(agent.id)}/vms`} className="back-link"><ArrowLeft size={15}/>返回虚拟机列表</a><VMConsole path={path} nodeName={agent.name} onName={onName}/></>;
}
export function GuestVMConsole({token}:{token:string}) {
  const client=useMemo(()=>consoleClient(token),[token]);
  return <VMConsole path="vm-console" client={client} guest/>;
}

function VMConsole({path,nodeName,client=api,guest=false,onName}:{path:string;nodeName?:string;client?:APIClient;guest?:boolean;onName?:(name:string)=>void}) {
  const resource=useResource<Snapshot>(path,8000,client);
  const jobs=useJobs(client,guest?'vm-console/tasks':'tasks');
  const [confirm,setConfirm]=useState<string>(),[share,setShare]=useState(false);
  const titleId=useId();
  const name=resource.data?.vm.name;
  useEffect(()=>{if(name)onName?.(name);},[name,onName]);
  if(resource.error!==undefined){
    if(resource.error instanceof APIError&&resource.error.status===404)return <Empty title="找不到这台虚拟机" detail={guest?'请联系管理员检查实例状态。':'请刷新虚拟机列表并检查实例是否仍在此宿主机上。'}/>;
    return <><h1 className="vm-console-title">虚拟机控制台</h1><Problem error={resource.error} retry={resource.reload}/></>;
  }
  if(!resource.data)return <Loading/>;
  const {vm,power_actions:actions,provider,expires_at:expires}=resource.data;
  const busy=jobs.busy.has('vm');
  const facts=[['实例 ID',vm.id],['操作系统',vm.os||'—'],...(nodeName?[['所属宿主机',nodeName]]:[]),['最近电源操作',vm.last_action?(powerActions[vm.last_action]??vm.last_action):'—']];
  const specs=[{label:'处理器',value:vm.vcpu,unit:'vCPU',Icon:Cpu},{label:'内存',value:vm.memory_gib,unit:'GiB',Icon:MemoryStick},{label:'系统磁盘',value:vm.disk_gib,unit:'GiB',Icon:HardDrive}];
  return <div className="vm-console">
    <section className="vm-hero" aria-labelledby={titleId}>
      <div className="vm-hero-content"><div className="vm-hero-kicker"><span className="vm-mark"><Monitor size={20} aria-hidden/></span><span>虚拟机控制台</span>{provider==='echo-simulator'&&<Badge variant="outline">模拟实例</Badge>}</div>
        <h1 id={titleId}>{vm.name}</h1><div className="vm-hero-meta"><Status value={vm.state}/><span>{vm.os||'操作系统未记录'}</span></div>
        <div className="vm-hero-actions"><Refresh pending={resource.pending} onClick={resource.reload}/>{!guest&&<Button size="sm" onClick={()=>setShare(true)}><Link2/>用户访问链接</Button>}{expires&&<span className="vm-expiry"><Timer size={15} aria-hidden/><DateCell raw={expires} text={`${formatTime(expires)} 到期`}/></span>}</div>
      </div>
      <div className="vm-art" aria-hidden="true"><div className="vm-art-display"><Monitor size={50} strokeWidth={1.1}/><div><i/><i/><i/></div></div><span/><span/></div>
    </section>
    <div className="vm-specs" aria-label="资源规格">{specs.map(({label,value,unit,Icon})=><section className="vm-spec" key={label}><span className="entity-icon"><Icon size={18} aria-hidden/></span><div><h2>{label}</h2><strong>{value} <small>{unit}</small></strong></div></section>)}</div>
    <div className="vm-detail-grid">
      <Panel title="实例信息" description="标识、系统和最近操作"><dl className="vm-facts">{facts.map(([key,value])=><div key={key}><dt>{key}</dt><dd>{value}</dd></div>)}<div><dt>操作时间</dt><dd><DateCell raw={vm.last_action_at} text={formatTime(vm.last_action_at)}/></dd></div></dl></Panel>
      <Panel title="电源管理" description={provider==='echo-simulator'?'通过 Agent 执行模拟电源操作。':'通过 Agent 执行电源操作。'}><div className="vm-power">
        {!!actions.length?<div className="vm-power-grid">{actions.map(action=>{const Icon=icons[action as keyof typeof icons]??Power;return <Button key={action} variant={action==='start'?'default':'outline'} disabled={busy} onClick={()=>setConfirm(action)}><Icon/>{powerActions[action]??action}</Button>;})}</div>:<p>当前没有可用的电源操作。</p>}
        <JobNotice jobs={jobs} taskLink={!guest}/>
      </div></Panel>
    </div>
    {confirm&&<FormSheet title={`${powerActions[confirm]} ${vm.name}`} description="操作将提交给此虚拟机。" confirm={powerActions[confirm]} destructive={['power_off','shutdown','restart'].includes(confirm)} close={()=>setConfirm(undefined)} submit={async()=>{await jobs.send('vm',`${path}/power`,'POST',{action:confirm},powerActions[confirm],resource.reload);}}/>}
    {share&&<ConsoleLinks path={`${path}/console-links`} close={()=>setShare(false)}/>}
  </div>;
}

function ConsoleLinks({path,close}:{path:string;close:()=>void}) {
  const links=useResource<ConsoleLink[]>(path),[power,setPower]=useState(false),[created,setCreated]=useState<{id:string;url:string}>(),[copied,setCopied]=useState(false),[busy,setBusy]=useState(''),[error,setError]=useState<unknown>();
  const permissionId=useId();
  async function issue() {
    if(busy)return;
    setError(undefined);setBusy('issue');setCopied(false);
    try {
      const link=await api<ConsoleLink&{token:string}>(path,'POST',{power});
      const url=new URL(location.href);url.search='';url.hash=`/console/${segment(link.token)}`;
      setCreated({id:link.id,url:url.toString()});links.reload();
    }catch(err){setError(err);}finally{setBusy('');}
  }
  async function revoke(id:string) {
    if(busy)return;
    setError(undefined);setBusy(id);
    try {await api(`${path}/${segment(id)}`,'DELETE');if(created?.id===id)setCreated(undefined);links.reload();}
    catch(err){setError(err);}finally{setBusy('');}
  }
  return <Sheet open onOpenChange={open=>{if(!open)close();}}><SheetContent className="editor-sheet"><SheetHeader><SheetTitle>用户访问链接</SheetTitle><SheetDescription>持有链接的用户可以访问这台虚拟机。链接有效期为 1 小时，可随时撤销。</SheetDescription></SheetHeader>
    <div className="form-body vm-share">
      {error!==undefined&&<Problem error={error}/>}
      <div className="vm-share-permission"><ShieldCheck size={20} aria-hidden/><div><label htmlFor={permissionId}>允许电源操作</label><p>默认只读。开启后可提交开机、关机等操作。</p></div><Switch id={permissionId} checked={power} onCheckedChange={setPower}/></div>
      <Button disabled={!!busy} onClick={()=>void issue()}><Link2/>生成访问链接</Button>
      {created&&<div className="vm-share-created"><Input aria-label="新访问链接" readOnly value={created.url} onFocus={event=>event.target.select()}/><div className="actions"><Button variant="outline" size="sm" onClick={async()=>{try{await navigator.clipboard.writeText(created.url);setCopied(true);}catch{setError('请选中输入框中的链接并手动复制。');}}}>{copied?<Check/>:<Copy/>}{copied?'已复制':'复制'}</Button><Button asChild variant="outline" size="sm"><a href={created.url} target="_blank" rel="noopener noreferrer">打开<ExternalLink/></a></Button></div></div>}
      <section className="vm-share-list"><h3>当前有效链接</h3>{links.error!==undefined?<Problem error={links.error} retry={links.reload}/>:links.pending&&!links.data?<Loading rows={1}/>:links.data?.length?<ul>{links.data.map(link=><li key={link.id}><span><strong>{link.power?'查看和电源操作':'只读'}</strong><small><DateCell raw={link.expires_at} text={`${formatTime(link.expires_at)} 到期`}/></small></span><Button disabled={!!busy} size="sm" variant="outline" onClick={()=>void revoke(link.id)}>撤销</Button></li>)}</ul>:<p>暂无有效链接。</p>}</section>
    </div>
  </SheetContent></Sheet>;
}
