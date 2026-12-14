const { chromium } = require("playwright"),
  fs = require("fs"),
  assert = require("node:assert/strict");
const path = require("node:path");
const fixture = process.env.CPA_SMARTOPS_BROWSER_FIXTURE;
assert.ok(
  fixture,
  "Set CPA_SMARTOPS_BROWSER_FIXTURE to the directory used by TestBrowserFixture",
);
const url = fs.readFileSync(path.join(fixture, "ui-url"), "utf8").trim();
assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/);

(async () => {
  const browser = await chromium.launch({ channel: "chrome", headless: true });
  const page = await browser.newPage({
    locale: "zh-CN",
    viewport: { width: 1380, height: 880 },
  });
  page.setDefaultTimeout(8000);
  let posts = 0,
    errors = 0;
  await page.route("**/*", (route) => {
    if (route.request().url().endsWith("/iq-tests/runs")) posts++;
    return route
      .request()
      .url()
      .startsWith(url + "/")
      ? route.continue()
      : route.abort();
  });
  page.on("pageerror", (e) => {
    console.log("pageerror", e.message.slice(0, 140));
    errors++;
  });
  page.on("response", (r) => {
    if (r.status() >= 400) console.log(r.status(), r.url());
  });
  const text = async () =>
    console.log((await page.locator("body").innerText()).slice(-380));
  const snap = async (name) =>
    page.screenshot({ path: path.join(fixture, name + ".png") });
  const btn = (s) => page.getByRole("button", { name: s, exact: true }).last();
  const tab = async (name) => {
    await page
      .locator(".ops-tabs")
      .last()
      .getByText(name, { exact: true })
      .click();
    await page
      .locator(".ops-tabs button[aria-current=page]")
      .filter({ hasText: name })
      .last()
      .waitFor();
    await page.evaluate(() =>
      Promise.all(
        document
          .getAnimations()
          .filter((a) => a.effect?.getTiming().iterations === 1)
          .map((a) => a.finished.catch(() => {})),
      ),
    );
  };
  const checkWidth = async (label) => {
    const dims = await page.evaluate(() => [
      document.documentElement.scrollWidth,
      innerWidth,
      ...Array.from(
        document.querySelectorAll(".ops-panel,.ops-tabs,.ops-gallery"),
      )
        .filter((e) => e.scrollWidth > e.clientWidth + 2)
        .map((e) => e.className),
    ]);
    console.log(label, dims);
    assert.ok(dims[0] <= dims[1] && dims.length === 2);
  };
  try {
    await page.goto(url + "/management.html#/smart-ops");
    await page.locator("input[type=password]").first().fill("local-mock-admin");
    await page.locator("input[type=password]").first().press("Enter");
    await page.locator(".ops-tabs").first().waitFor();
    await page
      .locator(".ops form select option")
      .filter({ hasText: "Mock A" })
      .first()
      .waitFor({ state: "attached" });
    await checkWidth("desktop");
    await snap("desktop");
    await tab("运维分组");
    const form = page.locator(".ops form").last();
    const groupName = "Studio " + Date.now();
    await form.locator("input").nth(0).fill(groupName);
    await form.locator("input").nth(1).fill("Public Studio");
    await form.locator("input[type=checkbox]").first().check();
    await form.locator("button").last().click();
    await page.getByText("已保存", { exact: true }).last().waitFor();
    await tab("分组策略");
    await page.getByText("v0 · 仅观察", { exact: true }).first().waitFor();
    page.on("dialog", async (dialog) => await dialog.accept());
    const policy = page.locator(".ops-panel").last();
    await policy.locator("fieldset input[type=checkbox]").first().check();
    await btn("预览").click();
    await page.getByText("预览结果，尚未保存", { exact: true }).waitFor();
    await btn("保存").click();
    await page.getByText("v1 · 应用策略", { exact: true }).first().waitFor();
    await btn("分组急停").click();
    await btn("恢复分组").waitFor();
    await btn("恢复分组").click();
    await btn("分组急停").waitFor();
    await page.getByText("回滚版本", { exact: true }).click();
    await btn("回滚版本 v0").click();
    await page.getByText("v4 · 仅观察", { exact: true }).first().waitFor();
    assert.equal(posts, 0);
    console.log("policy preview, approval, stop, resume and rollback passed");
    await tab("鹈鹕画廊");
    await form.locator("input[type=checkbox]").first().check();
    await form.locator("input[type=checkbox]").last().check();
    await form.locator("button").last().click();
    await page.getByText("已保存", { exact: true }).last().waitFor();
    await tab("GPT 账号测智");
    await form
      .locator("select")
      .first()
      .selectOption({ label: groupName + " · 1" });
    await form.locator("select").last().selectOption("random");
    await btn("抽取本轮题目").click();
    await form.locator("pre").waitFor();
    await btn("开始测试").click();
    await page.getByRole("dialog").waitFor();
    assert.equal(posts, 0);
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "hidden" });
    await btn("开始测试").click();
    await page.getByRole("dialog").getByText("开始测试").click();
    await page.locator(".ops-preview iframe").waitFor();
    assert.equal(posts, 1);
    await snap("report");
    console.log("completed 1 confirmed run");
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "hidden" });
    await tab("测智记录");
    await btn("测试报告").waitFor();
    await page.setViewportSize({ width: 390, height: 844 });
    await checkWidth("mobile history");
    await page.locator(".ops input[type=search]").last().fill("no-such-model");
    await page.locator(".ops-empty").last().waitFor();
    await page.locator(".ops input[type=search]").last().fill("gpt-5");
    await btn("测试报告").waitFor();
    await page.locator(".ops-cost summary").last().click();
    await page.locator(".ops-total").last().waitFor();
    await checkWidth("mobile costs");
    await tab("分组策略");
    await page.getByText("v4 · 仅观察", { exact: true }).first().waitFor();
    await checkWidth("mobile policy");
    await tab("定时计划");
    await checkWidth("mobile schedules");
    await form.locator("input").first().fill("Mock plan");
    await form.locator("input[type=number]").first().fill("2");
    await form.locator("select").first().selectOption({ index: 1 });
    await form.locator("input[type=checkbox]").first().check();
    await form.locator("button").last().click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText(/未来 24 小时计划轮次/).waitFor();
    await snap("schedule-confirm");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await btn("暂停计划").click();
    await page
      .locator(".ops-row")
      .filter({ hasText: "已暂停" })
      .last()
      .waitFor();
    assert.equal(posts, 1);
    await checkWidth("mobile saved plan");
    await tab("绘图题库");
    await page.locator("fieldset legend").first().waitFor();
    await checkWidth("mobile bank");
    await tab("GPT 账号测智");
    await checkWidth("mobile test");
    await snap("mobile");
    await page.goto(url + "/pelican-showcase");
    await page.locator("input[type=password]").fill("local-mock-client");
    await btn("进入画廊").click();
    await page.locator(".ops-art").first().waitFor();
    await checkWidth("mobile gallery");
    await page.locator(".ops-art").first().click();
    await page.locator(".ops-preview iframe").waitFor();
    assert.equal(
      await page.locator(".ops-preview iframe").getAttribute("sandbox"),
      "",
    );
    assert.equal(
      await page.evaluate(() =>
        JSON.stringify([localStorage, sessionStorage]).includes(
          "local-mock-client",
        ),
      ),
      false,
    );
    await page.keyboard.press("Escape");
    await btn("清除密钥").click();
    await page.locator("input[type=password]").waitFor();
    const languages = ["zh-CN", "zh-TW", "en", "ru", "tr", "ko", "vi"];
    const titles = new Set();
    for (const [i, language] of languages.entries()) {
      const theme = ["light", "dark", "white"][i % 3];
      await page.evaluate(
        ({ language, theme }) => {
          localStorage.setItem(
            "cli-proxy-language",
            JSON.stringify({ state: { language }, version: 0 }),
          );
          localStorage.setItem(
            "cli-proxy-theme",
            JSON.stringify({ state: { theme }, version: 0 }),
          );
        },
        { language, theme },
      );
      await page.reload();
      await page.locator(".ops-public input[type=password]").waitFor();
      await page.waitForFunction(
        (t) => (document.documentElement.dataset.theme || "light") === t,
        theme,
      );
      titles.add(await page.locator(".ops-public h2").innerText());
      await checkWidth(language + " " + theme);
      if (i < 3) await snap("gallery-" + theme);
    }
    assert.ok(titles.size >= 6);
    assert.equal(errors, 0);
    console.log("browser checks passed");
  } catch (e) {
    console.log(e.message.slice(0, 500));
    await text();
    await snap("failure");
    process.exitCode = 1;
  } finally {
    await browser.close();
    fs.writeFileSync(path.join(fixture, "ui-stop"), "done");
  }
})();
