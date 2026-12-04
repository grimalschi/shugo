// An SPA in the browser: which screen is shown, and what the screens read of
// the address. The browser itself navigates: by its Navigation API it follows
// links, forms, Back and location.assign, changes the address, scrolls and
// moves the focus. What is left is here: the address is looked up among the
// screens, their code is loaded, and what is shown is told to the view.
//
// The document of the SPA holds the table of the screens, which the build
// made of the names of the files. The server has the same table:
//
//   base     the address of the SPA
//   code     the files of the screens and their layouts: [the address of the
//            module, the parameters named in its path, the addresses of the
//            modules it imports]
//   screens  { route, segments, code }, code by the places in the list above,
//            the outermost layout first; one that names more of an address
//            comes earlier
//   missing  the code shown at an address without a screen; -1 stands for
//            the framework's own words
//   leave    addresses that fit a screen and are not its: the server sends
//            them on, or has files of public/ there

import { tick } from "svelte";

import Failed from "shugo:spa-failed";
import { decoded, find } from "shugo:spa-find";
import Missing from "shugo:spa-missing";

const table = JSON.parse(document.querySelector("script[data-shugo-screens]").textContent);

let now = $state.raw({ url: new URL(location.href), params: Object.freeze({}), route: { id: table.base }, status: 200, parts: [] });

// page is what the module shugo gives the files of an SPA: it follows the
// address.
export const page = {
  get url() {
    return now.url;
  },
  get pathname() {
    return now.url.pathname;
  },
  get params() {
    return now.params;
  },
  get route() {
    return now.route;
  },
  get status() {
    return now.status;
  },
};

// shown is what the view shows: the layouts and the screen, the outermost
// first. A part whose key changes is made anew: a screen for other
// parameters, and a layout for other ones that its own path names. So the
// script of a file reads page.params once, as that of a page does.
export const shown = {
  get parts() {
    return now.parts;
  },
};

// broke notes that the part at a place has failed: the next address makes it
// anew, though its parameters be the same.
export function broke(place) {
  failures[place] = (failures[place] ?? 0) + 1;
}

const failures = [];

// load loads the code of a screen or of a layout. The browser is told at once
// what the code imports, and does not wait for the code to learn it.
async function load(at) {
  const [module, , needs] = table.code[at];
  for (const href of needs) {
    if (told.has(href)) continue;
    told.add(href);
    document.head.append(Object.assign(document.createElement("link"), { rel: "modulepreload", href }));
  }
  components[at] = (await import(module)).default;
}

const told = new Set();

// The components whose code has come, by their places in the table.
const components = { "-1": Missing };

// look tells what an address shows: the screen it has, or the one for an
// address that has none. coming is the code that is not there yet.
function look(url) {
  const found = find(table.screens, url.pathname);
  const code = found ? found.screen.code : table.missing;
  const params = Object.freeze(found ? found.params : {});
  return {
    coming: code.filter((at) => !(at in components)),
    show() {
      // The place on the screen may have changed while the code came.
      const here = new URL(location.href);
      now = {
        url: here.pathname === url.pathname && here.search === url.search ? here : url,
        params,
        route: { id: found ? found.screen.route : table.base + "/404" },
        status: found ? 200 : 404,
        parts: code.map((at, place) => ({
          component: components[at],
          key: JSON.stringify([at, failures[place], at < 0 ? [] : table.code[at][1].map((name) => params[name])]),
        })),
      };
      return tick();
    },
  };
}

// go shows an address. When its code is there it is shown at once, so what
// writes into the address reads it from page.url right after; but not in the
// middle of showing the address before it. Of the addresses whose code is
// coming, the last one gone to is shown.
function go(url) {
  const { coming, show } = look(url);
  const going = (last = { left: false });
  if (coming.length === 0 && !$effect.tracking()) return show();
  return Promise.all(coming.map(load)).then(
    () => going === last && show(),
    // The code did not come: the network is down, or the site was built
    // anew. The server has what the address shows.
    () => going === last && !going.left && location.reload(),
  );
}

let last; // left tells that the browser is loading another document since

// navigate takes over a navigation to another screen. Any other is left to
// the browser: the server answers it, with a file, with a redirect, or, for
// an address of the SPA without a screen, with the document that shows it as
// it would be shown to whoever opens that address. For an address of this
// document, gone back to or written by a screen, the server is not asked, and
// it is shown here in any case.
function navigate(event) {
  const { destination, navigationType: type } = event;
  const url = new URL(destination.url);
  const here = destination.sameDocument || (find(table.screens, url.pathname) && !table.leave.includes(decoded(url.pathname)));
  if (!event.canIntercept || event.hashChange || event.downloadRequest !== null || event.formData || type === "reload" || !here) {
    if (last && !destination.sameDocument && event.downloadRequest === null) last.left = true;
    return;
  }
  // The screen stands as it stood when it writes its state into the address,
  // as a field does that is typed in: by history.pushState and replaceState,
  // which go to the same document, or with the query of its own address
  // replaced.
  const stands = type !== "traverse" && url.pathname === location.pathname && (destination.sameDocument || (type === "replace" && url.search !== location.search));
  const move = stands ? "manual" : "after-transition";
  event.intercept({ scroll: move, focusReset: move, handler: () => go(url) });
}

// begin shows the address the document was opened at, and those the browser
// goes to from then on. The document is there already, so code that does not
// come, or fails as it starts, is told of in its place.
export async function begin(mount) {
  const { coming, show } = look(new URL(location.href));
  const failed = [];
  const fail = (at, error) => {
    failed.push(at);
    components[at] = (anchor) => Failed(anchor, { error });
    reportError(error);
  };
  await Promise.all(coming.map((at) => load(at).catch((error) => fail(at, error))));
  show();
  for (const at of failed) delete components[at];
  // First what follows the address: a screen may go on as it is shown.
  follow();
  mount();
}

function follow() {
  if (globalThis.navigation) {
    navigation.addEventListener("navigate", navigate);
    // A place on the screen: the address has it, and nothing else changes.
    navigation.addEventListener("currententrychange", () => {
      const url = new URL(location.href);
      if (url.hash !== now.url.hash && url.pathname === now.url.pathname && url.search === now.url.search) now = { ...now, url };
    });
    return;
  }
  // A browser without the Navigation API loads a document for links and
  // forms. Track history updates written by the current screen.
  const changed = () => go(new URL(location.href));
  addEventListener("popstate", changed);
  for (const name of ["pushState", "replaceState"]) {
    const own = history[name];
    history[name] = (...given) => {
      own.apply(history, given);
      changed();
    };
  }
}
