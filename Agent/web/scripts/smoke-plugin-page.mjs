import { spawn } from "node:child_process";
import { cp, mkdir, mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium, expect } from "@playwright/test";

const [binary, zip] = process.argv.slice(2);
if (!binary || !zip) throw new Error("Usage: node web/scripts/smoke-plugin-page.mjs OPENICE PRESENTATION.zip");
const home = await mkdtemp(join(tmpdir(), "openice-page-"));
const pkg = "com.example.presentation";
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
let server, browser, serverErrors = "";
try {
  await cp("Interface", join(home, "Interface"), { recursive: true });
  await mkdir(join(home, "plugin"));
  await cp(zip, join(home, "plugin", "presentation.zip"));
  server = spawn(resolve(binary), ["serve", "--home", home, "--listen", "127.0.0.1:0"], {
    windowsHide: true, stdio: ["ignore", "ignore", "pipe"],
  });
  server.stderr.on("data", data => { serverErrors = (serverErrors + data).slice(-4000); });
  let local;
  for (let i = 0; i < 100 && server.exitCode === null; i++) {
    try { local = JSON.parse(await readFile(join(home, "data", "private", "runtime.json"), "utf8")); break; }
    catch { await delay(100); }
  }
  if (!local) throw new Error("Runtime not ready: " + serverErrors);
  const launch = await fetch(local.Origin + "/launch", { method: "POST", headers: { Authorization: "Bearer " + local.Secret } });
  if (!launch.ok) throw new Error("Launch ticket HTTP " + launch.status);
  const { ticket } = await launch.json();
  browser = await chromium.launch({ executablePath: process.env.OPENICE_TEST_BROWSER });
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  const failed = [];
  async function screenshot(file, panels) {
    if (!file) return;
    await expect.poll(() => panels.evaluateAll(nodes => nodes.every(node => getComputedStyle(node).opacity === "1"))).toBe(true);
    await page.screenshot({ path: file, animations: "disabled" });
  }
  page.on("pageerror", e => failed.push(e.message));
  page.on("console", m => { if (m.type() === "error") failed.push(m.text()); });
  page.on("response", res => {
    if (res.status() >= 400 && new URL(res.url()).pathname.startsWith("/plugin-ui/")) failed.push(res.status() + " " + new URL(res.url()).pathname);
  });
  try {
    await page.goto(local.Origin + "/#ticket=" + ticket);
    await expect(page.getByText("已连接", { exact: true })).toBeVisible();
    const shortcuts = page.getByRole("list", { name: "插件页面入口" });
    await expect(shortcuts.getByRole("button")).toHaveCount(2);
    await page.getByRole("main").getByRole("button", { name: /Echo 工作台.*com.example.presentation/ }).click();
    const main = page.getByRole("main");
    await expect(main.getByText("MIT License")).toBeVisible();
    const contractLink = main.getByRole("button", { name: "vm_manager", exact: true });
    if (await contractLink.count()) {
      await contractLink.click();
      await expect(page).toHaveURL(/\/contracts\/vm_manager$/);
      await expect(main.getByText("等待启用", { exact: true })).toBeVisible();
      await expect(main.getByText("/c/vm_manager/vms/:id/power", { exact: true })).toBeVisible();
      const provider = main.getByRole("listitem").filter({ hasText: pkg });
      await provider.getByRole("button", { name: "启用", exact: true }).click();
      await expect(provider.getByText("当前实现", { exact: true })).toBeVisible({ timeout: 8000 });
      if (process.env.OPENICE_TEST_CONTRACT_SCREENSHOT) {
        await expect(main.getByText("Echo 工作台已启用", { exact: true })).toBeVisible();
        await page.screenshot({ path: process.env.OPENICE_TEST_CONTRACT_SCREENSHOT, animations: "disabled" });
      }
      await main.getByRole("button", { name: "新建", exact: true }).click();
      const sheet = page.getByRole("dialog");
      await sheet.getByLabel("契约名称").fill("smoke-test");
      await sheet.getByLabel("路由前缀").fill("/c/smoke");
      await sheet.getByLabel("必需路由").fill("GET /hello");
      await sheet.getByRole("button", { name: "保存契约" }).click();
      await expect(main.getByText("/c/smoke/hello", { exact: true })).toBeVisible();
      await main.getByRole("button", { name: "编辑", exact: true }).click();
      await sheet.getByLabel("路由前缀").fill("/c/smoke-edited");
      await sheet.getByRole("button", { name: "保存契约" }).click();
      await expect(main.getByText("/c/smoke-edited/hello", { exact: true })).toBeVisible();
      await main.getByRole("button", { name: "编辑", exact: true }).click();
      await sheet.getByRole("switch", { name: "独占实现", exact: true }).click();
      await expect(sheet.getByLabel("路由前缀")).toHaveCount(0);
      await sheet.getByRole("button", { name: "保存契约" }).click();
      await expect(main.getByText("多实现", { exact: true })).toBeVisible();
      await expect(main.getByText("/hello", { exact: true })).toBeVisible();
      await main.getByRole("button", { name: "删除契约" }).click();
      await sheet.getByRole("button", { name: "确认删除" }).click();
      await expect(main.getByText("契约已删除", { exact: true })).toBeVisible();
      const protoContract = main.getByRole("button", { name: /vm_lookup/ });
      if (await protoContract.count()) {
        await protoContract.click();
        await expect(main.getByText("vm_lookup.pb", { exact: true })).toBeVisible();
        await expect(main.getByText("/c/vm_lookup/vms/lookup", { exact: true })).toBeVisible();
        await expect(main.getByText("lookup_vm", { exact: true })).toBeVisible();
        await expect(main.getByTitle("openice.vm.v1.VMDirectory.Lookup")).toHaveCount(2);
      }
      await main.getByRole("button", { name: /vm_manager/ }).click();
      await provider.getByRole("button", { name: /Echo 工作台/ }).click();
      await expect(main.getByText("MIT License")).toBeVisible();
    } else {
      await main.getByRole("button", { name: "启用插件", exact: true }).click();
      await expect(main.getByText("插件已启用", { exact: true })).toBeVisible({ timeout: 8000 });
    }
    const logo = main.locator(".plugin-hero img");
    await expect(logo).toHaveAttribute("src", /\/plugin-media\/com\.example\.presentation\/[a-f0-9]{64}$/);
    await expect.poll(() => logo.evaluate(el => el.naturalWidth)).toBe(48);
    await main.getByRole("button", { name: "配置", exact: true }).click();
    const count = main.getByRole("spinbutton", { name: "条数限制" });
    await expect(count).toHaveValue("12");
    await count.fill("18");
    await main.getByLabel("显示密度").selectOption("compact");
    await main.getByRole("button", { name: "保存配置" }).click();
    await expect(main.getByText("配置已保存")).toBeVisible();
    await page.reload();
    await expect(count).toHaveValue("18");
    await main.getByRole("button", { name: "页面", exact: true }).click();
    await expect(main.getByRole("button", { name: "打开 虚拟机管理" })).toBeVisible();
    await main.getByRole("button", { name: "打开 主机概览" }).click();
    await expect(page).toHaveURL(/\/web\/home$/);
    const panel = page.frameLocator("iframe.plugin-frame");
    await expect(panel.getByRole("heading", { name: "主机概览" })).toBeVisible();
    await expect(panel.getByText("HV-LAB-01", {exact:true})).toBeVisible();
    await expect(main.getByRole("button", { name: "配置", exact: true })).toHaveCount(0);
    await expect(panel.locator(".hv-card").first()).toHaveCSS("border-radius", "14px");
    await expect(shortcuts.getByRole("button", { name: "主机概览" })).toHaveAttribute("aria-current", "page");
    await screenshot(process.env.OPENICE_TEST_SCREENSHOT, panel.locator(".hv-card"));
    await panel.getByRole("button", { name: "管理虚拟机", exact: true }).click();
    await expect(page).toHaveURL(/\/web\/guide$/);
    await expect(panel.getByRole("heading", { name: "虚拟机管理" })).toBeVisible();
    await expect(shortcuts.getByRole("button", { name: "虚拟机管理" })).toHaveAttribute("aria-current", "page");
    const search = panel.getByRole("searchbox", { name: "搜索虚拟机" });
    const row = panel.getByRole("row", { name: /BACKUP-NODE-01/ });
    const state = row.locator("[data-vm-state]");
    await search.fill("BACKUP-NODE-01");
    await expect(row).toContainText("已关机");
    await row.getByRole("button", { name: "启动 BACKUP-NODE-01" }).click();
    await expect(state).toHaveText("运行中");
    await panel.getByRole("button", { name: "暂停 BACKUP-NODE-01", exact: true }).click();
    await expect(state).toHaveText("已暂停");
    await row.getByRole("button", { name: "恢复 BACKUP-NODE-01" }).click();
    await expect(state).toHaveText("运行中");
    await row.getByRole("button", { name: "关机 BACKUP-NODE-01" }).click();
    await expect(state).toHaveText("已关机");
    await row.getByRole("button", { name: "启动 BACKUP-NODE-01" }).click();
    await expect(state).toHaveText("运行中");
    await page.reload();
    await expect(state).toHaveText("运行中");
    await row.getByRole("button", { name: "查看 BACKUP-NODE-01" }).click();
    await screenshot(process.env.OPENICE_TEST_MANAGER_SCREENSHOT, panel.locator(".hv-card, .hv-detail-animate"));
    await page.getByLabel("浅色", { exact: true }).click();
    await expect(panel.locator("html")).toHaveAttribute("data-theme", "light");
    await shortcuts.getByRole("button", { name: "主机概览" }).click();
    await expect(panel.locator(".hv-activity").getByText("BACKUP-NODE-01")).toBeVisible();
    await page.getByRole("button", { name: "插件设置", exact: true }).click();
    await expect(page).toHaveURL(/\/config$/);
    await main.getByRole("button", { name: "停用插件", exact: true }).click();
    await expect(main.getByText("插件已停用", { exact: true })).toBeVisible();
    await shortcuts.getByRole("button", { name: "主机概览" }).click();
    await expect(main.getByText("启用插件后可打开此页面。")).toBeVisible();
    await expect(shortcuts.getByRole("button")).toHaveCount(2);
    await expect(page.locator("iframe.plugin-frame")).toHaveCount(0);
    if (failed.length) throw new Error(failed.join("\n"));
  } catch (err) {
    console.error("Browser diagnostics:", failed, "Server:", serverErrors);
    throw err;
  }
  console.log("Real sandbox plugin: contract management, configuration, navigation, theme, VM power operations, persistence and lifecycle passed.");
} finally {
  if (browser) await browser.close();
  if (server && server.exitCode === null) {
    const exited = new Promise(resolve => server.once("exit", resolve));
    server.kill();
    await Promise.race([exited, delay(2000)]);
  }
  await rm(home, { recursive: true, force: true, maxRetries: 4, retryDelay: 100 });
}
