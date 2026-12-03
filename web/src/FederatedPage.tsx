import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { LoaderCircle } from "lucide-react";
import { api, errText, pluginPages, pluginPath, type Plugin } from "./api";
import type { WebPage } from "./model";

const protocol="openice-ui-v1";
const maxInput=65536;

export function FederatedPage({plugin,page,navigate}:{plugin:Plugin;page:WebPage;navigate:(id:string)=>void}){
  const iframe=useRef<HTMLIFrameElement>(null);
  const [nonce]=useState(()=>crypto.randomUUID()),[state,setState]=useState<"loading"|"mounted"|"error">("loading");
  const target=useRef({plugin,navigate});
  useLayoutEffect(()=>{target.current={plugin,navigate};},[plugin,navigate]);
  const rev=plugin.web_revision;
  const dir=page.id?"_openice-pages/"+encodeURIComponent(page.id)+"/":"";
  const url=rev?`/plugin-ui/${encodeURIComponent(plugin.package)}/${rev}/${dir}_openice.html#${nonce}`:undefined;
  useEffect(()=>{
    if(!rev)return;
    let alive=true, inFlight=0, highest=0, leaving=false;
    const timer=window.setTimeout(()=>setState("error"),12000);
    const post=(data:object)=>iframe.current?.contentWindow?.postMessage({protocol,nonce,...data},"*");
    const sendTheme=()=>post({type:"theme",theme:document.documentElement.dataset.theme});
    const themeObserver=new MutationObserver(sendTheme);
    themeObserver.observe(document.documentElement,{attributes:true,attributeFilter:["data-theme"]});
    function message(e:MessageEvent){
      const d=e.data;
      if(e.source!==iframe.current?.contentWindow||e.origin!=="null"||d?.protocol!==protocol||d.nonce!==nonce)return;
      if(d.type==="ready"){sendTheme();return;}
      if(d.type==="mounted"){clearTimeout(timer);setState("mounted");return;}
      if(d.type==="navigate"&&typeof d.page==="string"){
        const nav=target.current;
        if(!leaving&&d.page!==page.id&&pluginPages(nav.plugin).some(p=>p.id===d.page)){leaving=true;nav.navigate(d.page);}
        return;
      }
      if(d.type!=="call"||!Number.isSafeInteger(d.id)||d.id<=highest)return;
      highest=d.id;
      const reply=(data:object)=>{if(alive)post({type:"result",id:d.id,...data});};
      if(typeof d.function!=="string"||!page.calls?.includes(d.function)) {reply({error:"此功能未开放给插件页面"});return;}
      try{
        const serialized=JSON.stringify(d.input??null);
        if(new TextEncoder().encode(serialized).length>maxInput||inFlight>=4)throw Error("请求超出限制");
      }catch(e){reply({error:errText(e)});return;}
      inFlight++;
      api(pluginPath(plugin,"web-call"),"POST",{revision:rev,page:page.id,function:d.function,input:d.input??null})
        .then(result=>reply({result})).catch(e=>reply({error:errText(e)})).finally(()=>{inFlight--;});
    }
    window.addEventListener("message",message);
    return ()=>{alive=false;clearTimeout(timer);themeObserver.disconnect();window.removeEventListener("message",message);};
  },[nonce,plugin.package,rev,page.id,JSON.stringify(page.calls??[])]);
  if(!url)return <div className="empty">启用插件后可打开此页面。</div>;
  return <div className="plugin-screen" data-mounted={state!=="loading"}>
    {state==="loading"&&<div className="plugin-screen-loading" role="status"><LoaderCircle size={17} className="spin"/>正在加载 {page.title||"插件页面"}…</div>}
    {state==="error"&&<p className="warning" role="alert">插件页面未完成加载。请查看插件日志或重新进入页面。</p>}
    <iframe className="plugin-frame" inert={state==="loading"} ref={iframe} src={url} title={page.title||"插件页面"} sandbox="allow-scripts" referrerPolicy="no-referrer"/>
  </div>;
}
