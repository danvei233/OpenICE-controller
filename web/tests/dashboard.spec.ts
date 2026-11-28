import { expect, test } from "@playwright/test";

test("local session, plugin controls, logs, CLI and narrow layout", async ({page}, testInfo) => {
  const pkg="com.example.provider";
  const provider={id:1,package:pkg,name:"基础服务",version:"1.0.0",author:"OPENICE",description:"提供可复用的基础接口。",types:["plugin"],dependencies:{},routes:[{method:"GET",path:"/health",enabled:true}],functions:[{name:"health",input:"{}",output:"string"}],status:"running",enabled:true};
  const consumer={...provider,id:2,name:"消费服务",package:"com.example.consumer",dependencies:{[pkg]:"1.0.0"}};
  let config={limit:10}, sessions=0, streams=0; const writes: unknown[]=[]; const errors:string[]=[];
  page.on("pageerror",e=>errors.push(e.message));
  await page.route("**/session",async r=>{sessions++;expect(r.request().postDataJSON()).toEqual({ticket:"test"});await r.fulfill({json:{ok:true,proof:"test-proof"},headers:{"Set-Cookie":"session=test; Path=/; HttpOnly; SameSite=Strict"}});});
  await page.route("**/api/v1/**",async r=>{
    const path=new URL(r.request().url()).pathname.split("/").at(-1);
    const payload=r.request().method()==="GET" ? null : r.request().postDataJSON();
    expect(r.request().headers()["x-openice-session"]).toBe("test-proof");
    expect(new URL(r.request().url()).search).toBe("");
    if(path==="events"){streams++;await r.fulfill({contentType:"text/event-stream",body:'event: log\ndata: {"time":"2026-01-01T10:00:01Z","package":"core","level":"warn","message":"测试实时事件"}\n\n'});return;}
    expect(r.request().headers().cookie).toContain("session=test");
    let body:unknown=null;
    if(path==="plugins") body=[provider,consumer];
    else if(path==="status") body={debug:false,platform:"linux/amd64"};
    else if(path==="logs") body=[{time:"2026-01-01T10:00:00Z",package:pkg,level:"info",message:"插件就绪"}];
    else if(path==="config"){if(payload)config=payload;body=config;}
    else if(path==="route"){provider.routes[0].enabled=payload.enabled;body={ok:true};}
    else if(path==="state"){writes.push(payload);provider.enabled=payload.enabled;provider.status=payload.enabled?"running":"disabled";body={ok:true};}
    else if(path==="command")body={message:"命令列表：help"};
    await r.fulfill({json:body});
  });
  await page.goto("/#ticket=test");
  await expect(page.getByText("插件就绪")).toBeVisible();
  expect(new URL(page.url()).hash).toBe("");
  await expect(page.getByText("测试实时事件").first()).toBeVisible();
  await expect.poll(()=>streams).toBeGreaterThan(1);
  await page.reload();
  await expect(page.getByText("插件就绪")).toBeVisible();
  expect(sessions).toBe(1);
  await page.screenshot({path:testInfo.outputPath("desktop.png"),fullPage:true});
  await page.getByLabel("日志级别").selectOption("WARN");
  await expect(page.getByText("插件就绪")).toHaveCount(0);
  await page.getByRole("button",{name:"路由",exact:true}).click();
  await page.getByRole("switch",{name:"GET /health"}).click();
  await expect(page.getByRole("switch",{name:"GET /health"})).not.toBeChecked();
  await page.getByRole("button",{name:"配置",exact:true}).click();
  await page.getByLabel("JSON 配置").fill("{");
  await page.getByRole("button",{name:"保存配置"}).click();
  await expect(page.getByText(/JSON 格式有误/)).toBeVisible();
  await page.getByLabel("JSON 配置").fill('{"limit":12}');
  await page.getByRole("button",{name:"保存配置"}).click();
  await expect(page.getByText("配置已保存")).toBeVisible();
  expect(config).toEqual({limit:12});
  await page.getByRole("button",{name:"停用插件"}).click();
  await expect(page.getByText("联动停用插件")).toBeVisible();
  await page.getByRole("button",{name:"确认停用"}).click();
  await expect(page.getByText("插件已停用")).toBeVisible();
  expect(writes).toEqual([{enabled:false,cascade:true}]);
  await page.getByLabel("控制台命令").fill("help");
  await page.getByRole("button",{name:"执行",exact:true}).click();
  await expect(page.getByText("命令列表：help")).toBeVisible();
  await page.getByLabel("搜索插件").fill("consumer");
  await page.getByRole("button",{name:/消费服务.*com.example.consumer/}).click();
  await page.getByRole("button",{name:"依赖",exact:true}).click();
  await expect(page.locator(".details").getByText(pkg)).toBeVisible();
  await page.setViewportSize({width:375,height:812});
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBe(375);
  await page.screenshot({path:testInfo.outputPath("mobile.png"),fullPage:true});
  expect(errors).toEqual([]);
});
