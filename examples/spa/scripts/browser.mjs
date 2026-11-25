// Run with Playwright CLI on an open page of this example.
async (page) => {
  const origin = new URL(page.url()).origin;
  const errors = [];
  let documents = 0;

  function check(condition, description) {
    if (!condition) throw new Error(description);
  }
  // shows waits for a screen, by its heading, and checks its address.
  async function shows(heading, address) {
    await page.getByRole("heading", { level: 1, name: heading, exact: true }).waitFor({ timeout: 5000 });
    const url = new URL(page.url());
    check(url.pathname + url.search === address, `${heading} is at ${url.pathname + url.search}, not at ${address}`);
  }
  // loads does something and checks how many documents the browser asked for.
  async function loads(count, act, description) {
    const before = documents;
    await act();
    check(documents - before === count, `${description}: ${documents - before} documents, not ${count}`);
  }
  const link = (name) => page.getByRole("link", { name, exact: true });

  page.on("pageerror", (error) => errors.push(error.message));
  page.on("request", (request) => {
    if (request.isNavigationRequest() && request.frame() === page.mainFrame()) documents++;
  });

  // A page of the shop has no code of the admin, and none of its styles.
  const home = await page.goto(origin + "/");
  await shows("Shop", "/");
  check(await page.locator("script[src*='/spa'], link[href*='/spa']").count() === 0, "the shop asks for nothing of the SPAs");
  check((await home.text()).includes("Add to basket"), "the server rendered the basket island");
  await page.getByRole("button", { name: "Add to basket" }).click();
  await page.getByText("In your basket: 2", { exact: true }).waitFor();

  // Whoever is not logged in is sent to another SPA, the page of the login.
  await page.evaluate(() => localStorage.clear());
  await page.goto(origin + "/admin/products?page=2");
  await shows("Log in", "/login?next=%2Fadmin%2Fproducts%3Fpage%3D2");
  await page.getByLabel("Name").fill("Ada");
  await loads(1, async () => {
    await page.getByRole("button", { name: "Log in" }).click();
    await shows("Products", "/admin/products?page=2");
    await link("Milk Jug").waitFor();
  }, "one SPA after another");
  await link("Dashboard").click();
  await shows("Dashboard", "/admin");
  check(await page.title() === "Dashboard", "the title of the screen");
  check(!(await page.locator("body").innerText()).includes("For the staff"), "the admin has no header of the shop");
  check(await page.evaluate(() => getComputedStyle(document.body).maxWidth) === "none", "the admin has no styles of the shop");

  // A click shows another screen in the same document, and the layout stays.
  await page.getByLabel("Note").fill("kept");
  await loads(0, async () => {
    await link("Products").click();
    await shows("Products", "/admin/products");
  }, "a link to a screen");
  check(await page.getByLabel("Note").inputValue() === "kept", "the layout stays as it was");
  check(await link("Products").getAttribute("aria-current") === "page", "page.url follows the address");

  // Where only the query changes, the screen stays too.
  await page.evaluate(() => { window.field = document.querySelector("input[type=search]"); });
  await loads(0, async () => {
    await link("Next").click();
    await shows("Products", "/admin/products?page=2");
    await link("Milk Jug").waitFor();
    await page.goBack();
    await shows("Products", "/admin/products");
    await link("Line Pitcher").waitFor();
  }, "the pages of a list, and Back");
  check(await page.evaluate(() => window.field === document.querySelector("input[type=search]")), "the screen stays as it was");
  await loads(0, async () => {
    await page.getByRole("searchbox", { name: "Search by title" }).pressSequentially("tray");
    await shows("Products", "/admin/products?q=tray&page=1");
  }, "typing into the address");
  check(await page.evaluate(() => document.activeElement === window.field), "the field keeps the focus");
  await link("Line Pitcher").waitFor({ state: "detached" });
  check(await page.getByRole("listitem").count() === 2, "the list is filtered by the address");

  // Other parameters make a screen anew.
  await loads(0, async () => {
    await link("Ash Tray").click();
    await shows("Ash Tray", "/admin/products/8");
    check(await page.getByLabel("Price").inputValue() === "61", "the price of the eighth product");
    await link("The next product").click();
    await shows("Linen Napkin", "/admin/products/9");
    check(await page.getByLabel("Price").inputValue() === "68", "the price of the ninth product");
  }, "from product to product");

  // Failed data loads show the error in the screen.
  const api = "**/api/products.json";
  await page.route(api, (route) => route.fulfill({ status: 503, body: "Unavailable" }));
  await page.goto(origin + "/admin/products/5");
  await page.getByText("The API answered 503", { exact: true }).waitFor();
  await page.unroute(api);

  await link("Settings").click();
  await shows("Settings", "/admin/settings");
  const dark = page.getByRole("checkbox", { name: "Dark" });
  await dark.check();
  await page.reload();
  await shows("Settings", "/admin/settings");
  check(await dark.isChecked(), "the setting survives a reload");

  // A product that is not there, and an address that is not there, show the
  // same screen; the second has the status of a page that is not there.
  await page.goto(origin + "/admin/products/12");
  await shows("Clay Vase", "/admin/products/12");
  await loads(0, async () => {
    await link("The next product").click();
    await shows("There is nothing here", "/admin/products/13");
  }, "a product that is not there");
  await link("Dashboard").click();
  await shows("Dashboard", "/admin");
  await link("a broken link").click();
  await shows("There is nothing here", "/admin/reports");
  for (const [address, status] of [["/admin", 200], ["/admin/products/5", 200], ["/admin/products/no", 200], ["/admin/reports", 404], ["/login", 200], ["/reports", 404]]) {
    const answer = await page.request.get(origin + address);
    check(answer.status() === status, `${address} is ${answer.status()}, not ${status}`);
  }

  // A link out of the SPA is a link to another document.
  await loads(1, async () => {
    await link("Shop").click();
    await shows("Shop", "/");
  }, "a link to the shop");
  await page.goBack();
  await shows("There is nothing here", "/admin/reports");
  check(errors.length === 0, JSON.stringify(errors));
  return { documents, errors };
}
