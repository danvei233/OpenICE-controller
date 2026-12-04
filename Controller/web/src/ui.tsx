import { useId, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { AlertCircle, ArrowRight, CircleCheck, Inbox, LoaderCircle, RefreshCw, Search, X } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { errorText } from './api';

export function PageHeading({title,description,actions,kicker}:{title:string;description?:string;actions?:ReactNode;kicker?:ReactNode}) {
  return <header className="page-heading"><div className="min-w-0">{kicker && <div className="eyebrow">{kicker}</div>}<h1>{title}</h1>{description && <p>{description}</p>}</div>{actions && <div className="actions">{actions}</div>}</header>;
}
export function Panel({title,description,actions,children,className=''}:{title:string;description?:string;actions?:ReactNode;children:ReactNode;className?:string}) {
  return <section className={`panel ${className}`}><div className="panel-head"><div><h2>{title}</h2>{description && <p>{description}</p>}</div>{actions && <div className="actions">{actions}</div>}</div>{children}</section>;
}
export function SearchBox({value,onChange,label}:{value:string;onChange:(v:string)=>void;label:string}) {
  return <div className="search-box"><Search aria-hidden="true" size={15}/><Input aria-label={label} placeholder={label} value={value} onChange={e=>onChange(e.target.value)} /></div>;
}
export function Empty({title='暂无记录',detail,action}:{title?:string;detail?:string;action?:ReactNode}) {
  return <div className="empty"><span className="empty-icon"><Inbox aria-hidden size={20}/></span><strong>{title}</strong>{detail && <p>{detail}</p>}{action}</div>;
}
export function Problem({error,retry,actions}:{error:unknown;retry?:()=>void;actions?:ReactNode}) {
  return <div role="alert" className="problem"><AlertCircle aria-hidden size={16}/><span>{errorText(error)}{actions}</span>{retry && <Button size="sm" variant="outline" onClick={retry}>重试</Button>}</div>;
}
export function Notice({children}:{children:ReactNode}) {
  return <div className="notice" role="status"><CircleCheck aria-hidden size={16}/><span>{children}</span></div>;
}
export function Loading({rows=3}:{rows?:number}) {
  return <div className="loading" role="status" aria-label="正在加载">{Array.from({length:rows},(_,i)=><Skeleton key={i} className="h-10 w-full"/>)}</div>;
}
export function Refresh({onClick,pending=false}:{onClick:()=>void;pending?:boolean}) {
  return <Button variant="outline" size="sm" onClick={onClick} disabled={pending}><RefreshCw className={pending?'animate-spin':''}/>刷新</Button>;
}
const statuses:Record<string,[string,string]> = {
  online:['在线','good'], reachable:['在线','good'], offline:['离线','danger'], unavailable:['不可用','danger'], healthy:['在线','good'],
  unknown:['待检查','quiet'], unchecked:['待检查','quiet'], auth_failed:['认证失败','danger'], tls_error:['TLS 错误','danger'], incompatible:['版本不兼容','warn'], task_unknown:['结果待确认','warn'], untested:['待检查','quiet'], stale:['待刷新','warn'], degraded:['异常','warn'],
  running:['运行中','good'], active:['运行中','good'], ready:['运行中','good'], enabled:['已启用','good'], started:['运行中','good'],
  starting:['启动中','warn'], pending:['等待中','warn'], queued:['排队中','warn'], blocked:['等待依赖','warn'],
  installed:['已安装','quiet'], discovered:['已发现','quiet'], stopped:['已停止','quiet'], disabled:['已停用','quiet'],
  succeeded:['已完成','good'], success:['成功','good'], ok:['成功','good'], accepted:['已接受','warn'], completed:['已完成','good'],
  failed:['执行失败','danger'], error:['异常','danger'], canceled:['已取消','quiet'], paused:['已暂停','warn'], off:['已关机','quiet'],
};
export const isOnline=(v:string)=>['online','reachable','healthy','ready','running','active'].includes(v?.toLowerCase());
export const isIssue=(v:string)=>['offline','unavailable','degraded','auth_failed','tls_error','incompatible','failed','error'].includes(v?.toLowerCase());
export function Status({value}:{value?:string}) {
  const [text,kind] = statuses[value?.toLowerCase()??'unknown'] ?? [value || '待检查','quiet'];
  return <Badge variant="outline" className={`status-chip status-${kind}`}><i aria-hidden />{text}</Badge>;
}
export function DateCell({raw,text}:{raw?:string|null;text:string}) { return <time dateTime={raw ?? undefined} title={raw ?? undefined}>{text}</time>; }
export function TaskLink({id}:{id:string}) { return <a className="text-link" href={`#/activity/tasks?task=${encodeURIComponent(id)}`}>查看任务 <ArrowRight aria-hidden size={13}/></a>; }
export function Field({label,hint,children}:{label:string;hint?:string;children:(id:string)=>ReactNode}) {
  const id=useId();
  return <div className="field"><label htmlFor={id}>{label}</label>{children(id)}{hint && <small id={`${id}-hint`}>{hint}</small>}</div>;
}
export function FormSheet({title,description,confirm,close,submit,children,destructive=false}:{title:string;description:string;confirm:string;close:()=>void;submit:(data:FormData)=>Promise<void>;children?:ReactNode;destructive?:boolean}) {
  const [busy,setBusy]=useState(false), [error,setError]=useState<unknown>();
  const [opener]=useState(()=>document.activeElement instanceof HTMLElement ? document.activeElement : null);
  const cancel=useRef<HTMLButtonElement>(null);
  async function save(e:FormEvent<HTMLFormElement>) {
    e.preventDefault(); if (busy) return;
    setBusy(true);setError(undefined);
    try { await submit(new FormData(e.currentTarget));close(); } catch (err) { setError(err); }
    finally {setBusy(false);}
  }
  return <Sheet open onOpenChange={open=>{if(!open&&!busy)close();}}><SheetContent className="editor-sheet" showCloseButton={false}
    onOpenAutoFocus={destructive ? event=>{event.preventDefault();cancel.current?.focus();} : undefined}
    onCloseAutoFocus={event=>{event.preventDefault();(opener?.isConnected?opener:document.getElementById('main-content'))?.focus();}}>
    <SheetHeader><SheetTitle>{title}</SheetTitle><SheetDescription>{description}</SheetDescription></SheetHeader>
    <form onSubmit={save}><div className="form-body">{error !== undefined && <Problem error={error}/ >}{children}</div><div className="form-actions"><Button ref={cancel} type="button" variant="outline" onClick={close} disabled={busy}>取消</Button><Button type="submit" variant={destructive?'destructive':'default'} disabled={busy}>{busy && <LoaderCircle className="animate-spin"/>}{confirm}</Button></div></form>
    <Button type="button" variant="ghost" size="icon-sm" className="editor-close" onClick={close} disabled={busy} aria-label="关闭"><X/></Button>
  </SheetContent></Sheet>;
}
