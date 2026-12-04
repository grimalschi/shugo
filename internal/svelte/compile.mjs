// The compiler of Svelte as Shugo runs it. It reads requests from its input,
// one JSON line each, and answers each with one JSON line, or with the
// errors in the file:
//
//   { path, source }                a template: the code Svelte compiled for
//                                   a server, its source map, the styles of
//                                   the component, the warnings of Svelte,
//                                   what Shugo needs to know of the file and
//                                   where it uses what works only in a
//                                   browser
//   { path, source, module }        a module with runes, a .svelte.js file:
//                                   its code for a server
//   { path, source, library }       a component of a package of npm: as a
//                                   template, without Shugo's checks
//   { path, source, island }        a component of an island, or a module
//                                   with runes when module is set too: its
//                                   code for the browser and for the server;
//                                   with library, one of a package of npm
//   { path, source, browser }       a component of an SPA, or a module with
//                                   runes when module is set too: its code
//                                   for the browser, which alone runs it
//   { path, source, lower }         the server code of an island bound to a
//                                   request: the program Go builds its HTML
//                                   by, see island-program.mjs
//
// The compiler is that of the package svelte, which the package shugo
// depends on, and so is acorn, the parser of JavaScript Svelte uses. The
// folder of the package and the version Shugo is made for come after the
// code.

import { createRequire } from 'node:module';
import { join } from 'node:path';
import { createInterface } from 'node:readline';

const [svelteFolder, version] = process.argv.slice(-2);
const fromSvelte = createRequire(join(svelteFolder, 'package.json'));
const svelte = fromSvelte('./compiler/index.js');
if (svelte.VERSION !== version) throw new Error(`Shugo is made for Svelte ${version}, and the compiler of ${svelteFolder} is ${svelte.VERSION}`);
const acorn = fromSvelte('acorn');
const parseGenerated = (code) => acorn.parse(code, { ecmaVersion: 'latest', sourceType: 'module', locations: true });


// compileTemplate compiles one template of a project for the server.
function compileTemplate(path, input) {
  const source = input.charCodeAt(0) === 0xfeff ? input.slice(1) : input;
  let result;
  try {
    result = svelte.compile(source, {
      filename: path,
      generate: 'server',
      css: 'external',
      runes: true,
      modernAst: true,
      discloseVersion: false,
    });
  } catch (error) {
    if (!Array.isArray(error?.position)) throw error;
    return { errors: [problem(source, error.position[0], told(source, error))] };
  }
  const look = new Look(source, result.ast);
  if (look.errors.length > 0) return { errors: [...look.errors, ...look.islandErrors].sort((a, b) => a.line - b.line || a.column - b.column) };
  return {
    code: result.js.code,
    map: JSON.stringify(result.js.map),
    css: result.css?.code ?? '',
    warnings: result.warnings
      .filter((w) => !staticPages.has(w.code) && !look.quiet.has(w.position?.[0]))
      .map((w) => problem(source, w.position?.[0] ?? 0, w.message)),
    browserOnly: look.browser(result.ast),
    islandErrors: look.islandErrors,
    facts: look.facts,
  };
}

// compileLibrary compiles a component of a package of npm for the server.
// It is the package's own: Svelte tells by the file whether it is written
// with runes, as SvelteKit leaves it to the packages, and Shugo neither
// checks it nor warns of it, since the site cannot change it. What Shugo
// needs to know of where it may be shown is read as of a template.
function compileLibrary(path, input) {
  const source = input.charCodeAt(0) === 0xfeff ? input.slice(1) : input;
  let result;
  try {
    result = svelte.compile(source, {
      filename: path,
      generate: 'server',
      css: 'external',
      modernAst: true,
      discloseVersion: false,
    });
  } catch (error) {
    if (!Array.isArray(error?.position)) throw error;
    return { errors: [problem(source, error.position[0], error.message)] };
  }
  return {
    code: result.js.code,
    map: JSON.stringify(result.js.map),
    css: result.css?.code ?? '',
    warnings: [],
    facts: new Look(source, result.ast).facts,
  };
}

// compileModule compiles a module with runes for the server.
function compileModule(path, source) {
  let result;
  try {
    result = svelte.compileModule(source, { filename: path, generate: 'server' });
  } catch (error) {
    if (!Array.isArray(error?.position)) throw error;
    return { errors: [problem(source, error.position[0], told(source, error))] };
  }
  return {
    code: result.js.code,
    map: JSON.stringify(result.js.map),
    warnings: result.warnings.filter((w) => !staticPages.has(w.code)).map((w) => problem(source, w.position?.[0] ?? 0, w.message)),
  };
}

// compileIsland compiles a component of an island, or a module with runes,
// for the browser and for the server, with the same options as a template.
// Its styles come from the code for the browser. A file of a package of npm,
// library, is compiled as compileLibrary has it: with runes or without, by
// the file, and without warnings.
function compileIsland(path, source, module, library) {
  let client, server;
  try {
    if (module) {
      client = svelte.compileModule(source, { filename: path, generate: 'client' });
      server = svelte.compileModule(source, { filename: path, generate: 'server' });
    } else {
      const options = { filename: path, css: 'external', discloseVersion: false, ...(library ? {} : { runes: true }) };
      client = svelte.compile(source, { ...options, generate: 'client' });
      server = svelte.compile(source, { ...options, generate: 'server' });
    }
  } catch (error) {
    if (!Array.isArray(error?.position)) throw error;
    return { errors: [problem(source, error.position[0], told(source, error))] };
  }
  return {
    client: client.js.code,
    server: server.js.code,
    map: JSON.stringify(server.js.map),
    css: client.css?.code ?? '',
    warnings: library ? [] : client.warnings.map((w) => problem(source, w.position?.[0] ?? 0, w.message)),
  };
}

// compileBrowser compiles a component of an SPA, or a module with runes, for
// the browser, with the same options as a template: no server runs it. What
// Shugo needs to know of it, and its own mistakes, are read of it as of a
// template. A file of a package of npm, library, is compiled as
// compileLibrary has it.
function compileBrowser(path, input, module, library) {
  const source = input.charCodeAt(0) === 0xfeff ? input.slice(1) : input;
  let result;
  try {
    result = module
      ? svelte.compileModule(source, { filename: path, generate: 'client' })
      : svelte.compile(source, { filename: path, generate: 'client', css: 'external', modernAst: true, discloseVersion: false, ...(library ? {} : { runes: true }) });
  } catch (error) {
    if (!Array.isArray(error?.position)) throw error;
    return { errors: [problem(source, error.position[0], told(source, error, inBrowser))] };
  }
  const look = module || library ? null : new Look(source, result.ast, true);
  if (look?.errors.length > 0) return { errors: look.errors };
  return {
    code: result.js.code,
    map: JSON.stringify(result.js.map),
    css: result.css?.code ?? '',
    warnings: library ? [] : result.warnings.map((w) => problem(source, w.position?.[0] ?? 0, w.message)),
    renders: look?.facts.renders ?? false,
    paths: look?.paths ?? null,
  };
}

// lower makes the program of an island bound to a request from its server
// code. A mistake is told at its place in that code.
function lower(code) {
  try {
    return { program: lowerIsland(code, parseGenerated) };
  } catch (error) {
    const at = error.start ?? error.loc;
    if (at === undefined) throw error;
    return { errors: [{ line: at.line, column: at.column + 1, message: error.message.replace(/\s*\(\d+:\d+\)$/, '') }] };
  }
}

// told is what Shugo says of a mistake: the message of Svelte, or one that
// tells better what to write.
function told(source, error, said = messages) {
  if (error.code === 'js_parse_error' && /^<[a-zA-Z]/.test(source.slice(error.position[0]))) {
    return 'markup cannot stand inside {…}: show it under a condition with {#if …}…{/if}, and repeat it with {#each … as …}…{/each}';
  }
  return said[error.code] ?? error.message;
}

// What Shugo says in place of Svelte, for a mistake it explains better.
const messages = {
  experimental_async: 'a page is computed without waiting: its data comes from query of the module shugo, which answers at once, so there is nothing to wait for. What takes time and needs doing once, such as making a highlighter, can be awaited at the top of <script module> or of a module in src/lib/ and used here',
};

// The same of the files of an SPA, which live in the browser.
const inBrowser = {
  experimental_async: 'a screen does not wait in its script: keep the promise, const product = fetch(…).then((response) => response.json()), and wait for it in the markup, {#await product then product}…{/await}',
};

// What a file of an SPA cannot take from the module shugo, and why.
const noDatabase = 'the data database of the site is not in the browser, where an SPA lives: take the data from an API with fetch';
const notInBrowser = new Map([
  ['query', `query reads the data database: ${noDatabase}`],
  ['search', `search reads the data database: ${noDatabase}`],
  ['paginate', 'paginate cuts lists of the data database into pages made ahead: in an SPA the number of the page comes from the address, page.url.searchParams.get("page"), and the part of the list from an API'],
  ['site', 'site lists the routes and the pages Shugo makes ahead, and they are not in the browser, where an SPA lives: take the list from an API with fetch'],
]);

// The warnings of Svelte about what changes in a browser: a page of a
// static site is rendered once, and nothing on it changes. An island is
// compiled for the browser too, and warned about there.
const staticPages = new Set([
  'state_referenced_locally',
  'non_reactive_update',
  'binding_property_non_reactive',
  'perf_avoid_inline_class',
  'perf_avoid_nested_class',
  'store_rune_conflict',
]);

// What works only in a browser. A page of a static site is HTML that Svelte
// renders once, on a server, and none of its code runs in the browser: there
// these do nothing, and Svelte says nothing of it, since the same file may be
// a part of an island too, compiled for the browser. A rule has a code, the
// types of the nodes it looks at, of the markup and of the scripts, and finds
// what to say of one such node, or nothing; it is given the node, the node of
// the markup it stands on, and the Look of the file. The build warns of what
// the rules found in a template that a page shows and no island does: see
// Template.BrowserOnly in svelte.go. A component of a package is not looked
// at: the site cannot change it. A new rule goes here, with its cases in
// TestBrowserOnly.
const renderedOnce = 'the page is rendered once, on the server';
const makeIsland = 'make the part that needs the browser an .island.svelte component';
const browserOnly = [
  {
    // Svelte leaves out of the HTML of a server an attribute that starts
    // with on and holds an expression, as is_event_attribute of Svelte
    // tells it, and the event directive of Svelte 4.
    code: 'static_event_handler',
    types: ['Attribute', 'OnDirective'],
    find(node, parent) {
      if (!elements.has(parent?.type)) return;
      if (node.type === 'OnDirective') return `on:${node.name} does nothing on a static page: ${renderedOnce}, and Svelte leaves the handler out of its HTML; ${makeIsland}`;
      if (node.name.startsWith('on') && isExpression(node)) return `${node.name} does nothing on a static page: ${renderedOnce}, and Svelte leaves the handler out of its HTML; ${makeIsland}`;
    },
  },
  {
    code: 'static_state',
    types: ['CallExpression'],
    find(node, parent, look) {
      const rune = look.rune(node.callee);
      if (rune === '$state' || rune === '$state.raw') return `${rune} does nothing on a static page: ${renderedOnce}, and nothing on it changes, so ${rune}(x) is just x; write the value itself, or ${makeIsland}`;
    },
  },
  {
    code: 'static_effect',
    types: ['CallExpression'],
    find(node, parent, look) {
      const rune = look.rune(node.callee);
      if (rune === '$effect' || rune === '$effect.pre' || rune === '$effect.root') return `${rune} never runs on a static page: effects run in the browser, and ${renderedOnce}; compute the value in the script, or ${makeIsland}`;
    },
  },
  {
    code: 'static_mount',
    types: ['CallExpression'],
    find(node, parent, look) {
      if (look.svelteFunction(node.callee) === 'onMount') return `onMount never runs on a static page: components mount in the browser, and ${renderedOnce}; ${makeIsland}`;
    },
  },
  {
    // What a binding of a component passes, Svelte passes on a server too;
    // an element and the component itself are in the browser alone.
    code: 'static_binding',
    types: ['BindDirective'],
    find(node, parent) {
      if (elements.has(parent?.type) || node.name === 'this') return `bind:${node.name} binds nothing on a static page: ${renderedOnce}, and the variable keeps the value it has there; ${makeIsland}`;
    },
  },
  {
    code: 'static_action',
    types: ['UseDirective'],
    find: (node) => `use:${node.name} never runs on a static page: actions run in the browser, and ${renderedOnce}; ${makeIsland}`,
  },
  {
    code: 'static_transition',
    types: ['TransitionDirective', 'AnimateDirective'],
    find(node) {
      if (node.type === 'AnimateDirective') return `animate:${node.name} never plays on a static page: animations run in the browser, and ${renderedOnce}; ${makeIsland}`;
      const directive = node.intro && node.outro ? 'transition' : node.intro ? 'in' : 'out';
      return `${directive}:${node.name} never plays on a static page: transitions run in the browser, and ${renderedOnce}; ${makeIsland}`;
    },
  },
  {
    code: 'static_attachment',
    types: ['AttachTag'],
    find: () => `{@attach …} never runs on a static page: attachments run in the browser, and ${renderedOnce}; ${makeIsland}`,
  },
  {
    // On a server every value of the module is undefined.
    code: 'static_window',
    types: ['ImportDeclaration'],
    find(node) {
      if (node.source.value === 'svelte/reactivity/window' && node.specifiers.length > 0) {
        return `svelte/reactivity/window gives nothing on a static page: ${renderedOnce}, where innerWidth.current and the rest are undefined; ${makeIsland}`;
      }
    },
  },
];

// The rules of browserOnly by the types of nodes they look at.
const browserRules = new Map();
for (const rule of browserOnly) {
  for (const type of rule.types) browserRules.set(type, [...(browserRules.get(type) ?? []), rule]);
}

// The nodes that stand for an element of the page in the browser, where
// handlers, bindings and actions would work.
const elements = new Set(['RegularElement', 'SvelteElement', 'SvelteWindow', 'SvelteDocument', 'SvelteBody']);

// isExpression tells whether an attribute holds one expression, onclick={…}
// or onclick="{…}", as is_expression_attribute of Svelte tells it.
function isExpression(attribute) {
  const { value } = attribute;
  return (value !== true && !Array.isArray(value)) || (Array.isArray(value) && value.length === 1 && value[0].type === 'ExpressionTag');
}

// The runes of Svelte 5.59.1, as is_rune of Svelte knows them.
const runes = new Set([
  '$state', '$state.raw', '$state.eager', '$state.snapshot', '$derived', '$derived.by', '$props', '$props.id', '$bindable',
  '$effect', '$effect.pre', '$effect.tracking', '$effect.root', '$effect.pending', '$inspect', '$inspect().with', '$inspect.trace', '$host',
]);

// keypath returns what a callee is written as, $state.raw or
// $inspect().with, as get_global_keypath of Svelte reads it; nothing for a
// computed one.
function keypath(node) {
  let path = '';
  for (; node.type === 'MemberExpression'; node = node.object) {
    if (node.computed || node.property.type !== 'Identifier') return;
    path = '.' + node.property.name + path;
  }
  if (node.type === 'CallExpression' && node.callee.type === 'Identifier') {
    path = '()' + path;
    node = node.callee;
  }
  if (node.type === 'Identifier') return node.name + path;
}

// boundNames returns the names a pattern of a declaration binds.
function boundNames(pattern) {
  switch (pattern?.type) {
    case 'Identifier':
      return [pattern.name];
    case 'ObjectPattern':
      return pattern.properties.flatMap((p) => boundNames(p.type === 'RestElement' ? p.argument : p.value));
    case 'ArrayPattern':
      return pattern.elements.flatMap(boundNames);
    case 'RestElement':
      return boundNames(pattern.argument);
    case 'AssignmentPattern':
      return boundNames(pattern.left);
    default:
      return [];
  }
}

// problem is a message about a place in a file: its line and its column,
// both from 1, the column in characters.
function problem(source, at, message) {
  let line = 1;
  let start = 0;
  for (let i = source.indexOf('\n'); i !== -1 && i < at; i = source.indexOf('\n', i + 1)) {
    line++;
    start = i + 1;
  }
  return { line, column: [...source.slice(start, at)].length + 1, message: message.replace(/\s*\n\s*/g, ' ') };
}

// The tags of Shugo's first syntax and of Svelte 4, with what to write instead.
const oldTags = {
  'g-if': '{#if condition}…{:else if other}…{:else}…{/if}',
  'g-else-if': '{:else if condition} inside {#if}',
  'g-else': '{:else} inside {#if} or {#each}',
  'g-for': '{#each items as item, i}…{/each}',
  'g-html': '{@html value}',
  'g-slot': '{@render children?.()}, with children taken from $props()',
  'g-fragment': "{#snippet name()}…{/snippet} inside the component's tag",
  slot: '{@render children?.()}, with children taken from $props(): Svelte 5 passes markup as snippets',
};

// The functions of Svelte that pass values down the tree of components
// without parameters: a component that uses them depends on where it stands.
const contextFunctions = new Set(['getContext', 'setContext', 'hasContext', 'getAllContexts', 'createContext']);

// Look reads what Shugo needs to know of a template from its tree, finds
// the mistakes that are Shugo's own, and, asked with browser, the uses of
// what works only in a browser.
//
//   page     it imports page or paginate from the module shugo: it shows
//            what differs from page to page
//   context  it uses the context of Svelte
//   id       it calls $props.id()
//   select   it shows a snippet inside a <select>, whose value chooses the
//            <option> the snippet shows
//   renders  it shows a snippet: a layout shows the page with {@render children()}
//   paths    its <script module> exports getStaticPaths
//   islands  the islands it imports: [{ source, request }], request when a
//            tag binds a prop of the island to the data of a request
//
// A file of an SPA, spa, lives in the browser: an island in it is a component
// like any other, and paths is where it lists pages, which an SPA does not.
class Look {
  constructor(source, ast, spa = false) {
    this.source = source;
    this.spa = spa;
    this.paths = null;
    this.errors = [];
    this.islandErrors = []; // what an island on a page cannot be given
    this.quiet = new Set(); // where a warning of Svelte is answered by Shugo
    this.facts = { page: false, context: false, id: false, select: false, renders: false, paths: false, islands: [] };
    this.islands = new Map(); // the name an island is imported under → { source, request }
    this.svelteImports = new Map(); // the name a function of svelte is imported under → its name there, or * for the module
    this.declared = new Map(); // a name the scripts declare at their top → what gives it its value
    if (ast.options?.runes === false) {
      const at = ast.options.attributes.find((a) => a.name === 'runes')?.start ?? ast.options.start;
      this.error(at, 'runes={false} turns on the syntax of Svelte 4, and the templates of Shugo are written with runes: take this option away, take props with $props() and write $derived(…) in place of $:');
    }
    if (ast.module) this.script(ast.module, true);
    if (ast.instance) this.script(ast.instance, false);
    this.fragment(ast.fragment, [], null);
    // An island imported under two names is one island, bound to a request
    // when either tag binds it.
    const bySource = new Map();
    for (const { source, request } of this.islands.values()) {
      bySource.set(source, { source, request: request || (bySource.get(source)?.request ?? false) });
    }
    this.facts.islands = [...bySource.values()];
  }

  error(at, message) {
    this.errors.push(problem(this.source, at, message));
  }

  islandError(at, message) {
    this.islandErrors.push(problem(this.source, at, message));
  }

  // browser has the rules of browserOnly look at every node of the scripts
  // and of the markup of the file's tree, and returns what they found in the
  // order of the file: [{ code, line, column, message }].
  browser(ast) {
    const found = [];
    for (const part of [ast.module, ast.instance, ast.fragment]) {
      walk(part, (node, parent) => {
        for (const rule of browserRules.get(node.type) ?? []) {
          const message = rule.find(node, parent, this);
          if (message) found.push({ at: node.start, code: rule.code, message });
        }
      });
    }
    found.sort((a, b) => a.at - b.at);
    return found.map(({ at, code, message }) => ({ code, ...problem(this.source, at, message) }));
  }

  // rune returns the rune a call calls, as $state or $effect.pre, or
  // nothing. A script cannot declare a name that starts with $, but $state
  // is the store state, as Svelte reads it, when the file declares state
  // otherwise than by a rune, or takes it from $props().
  rune(callee) {
    const path = keypath(callee);
    if (!runes.has(path)) return;
    const store = path.slice(1).split(/[.(]/)[0];
    if (this.declared.has(store)) {
      const init = this.declared.get(store);
      const by = init?.type === 'CallExpression' ? keypath(init.callee) : undefined;
      if (!runes.has(by) || (store !== 'props' && by === '$props')) return;
    }
    return path;
  }

  // svelteFunction returns the name in the module svelte of the function a
  // call calls, onMount for onMount(…) or svelte.onMount(…), or nothing.
  svelteFunction(callee) {
    if (callee.type === 'Identifier') {
      const name = this.svelteImports.get(callee.name);
      return name === '*' ? undefined : name;
    }
    if (callee.type === 'MemberExpression' && !callee.computed && callee.object.type === 'Identifier' && this.svelteImports.get(callee.object.name) === '*') {
      return callee.property.name;
    }
  }

  // document tells, once for a template, that it writes the document around
  // the pages, which src/document.html writes.
  document(node) {
    if (this.toldDocument) return;
    this.toldDocument = true;
    this.error(node.start, `${this.source.slice(node.start, this.source.indexOf('>', node.start) + 1)} is written in src/document.html, the document every page stands in: a layout starts with what goes into the <body>, and a page gives the <head> what it needs with <svelte:head>`);
  }

  script(script, module) {
    for (const node of script.content.body) {
      this.declare(node.type === 'ExportNamedDeclaration' ? node.declaration : node);
      switch (node.type) {
        case 'ImportDeclaration':
          this.imports(node);
          break;
        case 'ExportAllDeclaration':
          if (node.source.value === 'shugo') this.facts.page = true;
          break;
        case 'ExportNamedDeclaration':
          if (node.source?.value === 'shugo' && node.specifiers.some((s) => ['page', 'paginate'].includes(s.local.name))) this.facts.page = true;
          if (module && !this.spa && exportsName(node, 'ssr')) {
            this.error(node.start, 'ssr is an option of SvelteKit: a page that lives in the browser alone is an SPA, and its name says so, login.spa.svelte; so does the name of a folder of such pages, admin.spa/');
          }
          if (exportsName(node, 'getStaticPaths')) {
            this.paths ??= problem(this.source, node.start, '');
            if (this.spa || module) this.facts.paths = true;
            else this.error(node.start, 'getStaticPaths goes into <script module>, which runs once for the file: <script module> export function getStaticPaths() { … } </script>');
          }
          break;
      }
    }
    if (!module) {
      walk(script.content, (node) => {
        if (node.type === 'MemberExpression' && node.object.type === 'Identifier' && node.object.name === '$props' && node.property.name === 'id') {
          this.facts.id = true;
        }
      });
    }
  }

  // declare notes the names a statement at the top of a script declares,
  // each with what gives it its value, as the scope of Svelte has them. The
  // tree has no types: Svelte takes them away before.
  declare(node) {
    switch (node?.type) {
      case 'ImportDeclaration':
        for (const s of node.specifiers) this.declared.set(s.local.name, node);
        break;
      case 'VariableDeclaration':
        for (const d of node.declarations) {
          for (const name of boundNames(d.id)) this.declared.set(name, d.init);
        }
        break;
      case 'FunctionDeclaration':
      case 'ClassDeclaration':
        this.declared.set(node.id.name, node);
        break;
    }
  }

  imports(node) {
    const from = node.source.value;
    for (const s of node.specifiers) {
      const name = s.type === 'ImportSpecifier' ? s.imported.name ?? s.imported.value : s.type === 'ImportNamespaceSpecifier' ? '*' : 'default';
      if (from === 'shugo' && (name === 'page' || name === 'paginate' || name === '*')) this.facts.page = true;
      if (from === 'svelte' && (contextFunctions.has(name) || name === '*')) this.facts.context = true;
      if (from === 'svelte' && name !== 'default') this.svelteImports.set(s.local.name, name);
      if (this.spa && from === 'shugo' && notInBrowser.has(name)) this.error(s.start, notInBrowser.get(name));
      if (this.spa || !from.endsWith('.island.svelte')) continue;
      if (name === 'default') this.islands.set(s.local.name, { source: from, request: false });
      else this.islandError(s.start, `import an island as a default component: import ${s.local.name} from "${from}"`);
    }
  }

  // fragment looks at the nodes of a template. inside are the names of the
  // elements around them, and parent the node they stand in.
  fragment(fragment, inside, parent) {
    for (const node of fragment?.nodes ?? []) this.node(node, inside, parent);
  }

  node(node, inside, parent) {
    if (Object.hasOwn(oldTags, node.name ?? '') && ['RegularElement', 'SlotElement', 'Component'].includes(node.type)) {
      this.error(node.start, `there is no <${node.name}>: write ${oldTags[node.name]}`);
    }
    // slot="…" right inside the tag of a component is a slot of Svelte 4;
    // elsewhere it is the slot of a custom element.
    const inComponent = ['Component', 'SvelteComponent', 'SvelteSelf'].includes(parent?.type);
    for (const a of node.attributes ?? []) {
      if ((a.type === 'Attribute' && a.name === 'slot' && inComponent) || a.type === 'LetDirective') {
        this.error(a.start, `${a.type === 'Attribute' ? 'slot="…"' : 'let:'} is a part of the slots of Svelte 4: write {#snippet name()}…{/snippet} inside the component's tag and {@render name()} in the component`);
      }
    }
    switch (node.type) {
      case 'SvelteFragment':
        this.error(node.start, "<svelte:fragment> is a part of the slots of Svelte 4: write {#snippet name()}…{/snippet} inside the component's tag");
        break;
      case 'RenderTag':
        this.facts.renders = true;
        if (inside.includes('select')) this.facts.select = true;
        break;
      case 'RegularElement':
        if (['!doctype', 'html', 'head', 'body'].includes(node.name.toLowerCase()) && !inside.includes('svg')) this.document(node);
        this.notBound(node);
        break;
      case 'SvelteComponent':
        if (node.expression.type === 'Identifier' && this.islands.has(node.expression.name)) {
          this.islandError(node.start, `a Svelte island is rendered by its imported tag: <${node.expression.name} />`);
        }
        break;
      case 'Component': {
        const island = this.islands.get(node.name);
        if (island) this.island(node, island, inside);
        else this.notBound(node);
        break;
      }
    }
    const within = node.type === 'RegularElement' || node.type === 'SvelteHead' ? [...inside, node.type === 'SvelteHead' ? 'svelte:head' : node.name] : inside;
    for (const key of ['fragment', 'consequent', 'alternate', 'body', 'fallback', 'pending', 'then', 'catch']) {
      if (node[key]?.type === 'Fragment') this.fragment(node[key], within, node);
    }
  }

  // notBound tells of request:name={…} on a tag that is not of an island.
  notBound(node) {
    for (const a of node.attributes) {
      if (a.type === 'Attribute' && a.name.startsWith('request:')) {
        this.quiet.add(a.start);
        if (this.spa) this.error(a.start, `${a.name} has the server render an island with the search of the address, and an SPA lives in the browser alone: take the data from an API with fetch`);
        else this.error(a.start, `${a.name} binds a prop on an .island.svelte component to the data of a request, and <${node.name}> is not one`);
      }
    }
  }

  // island looks at the tag of an island: it takes JSON props alone, and may
  // bind some of them to the data of a request with request:name={…}.
  island(node, island, inside) {
    const place = ['svelte:head', 'svg', 'select', 'option', 'optgroup', 'textarea', 'template'].find((name) => inside.includes(name));
    if (place) this.islandError(node.start, `the Svelte island <${node.name}> needs a place for its wrapper in the HTML body, and stands inside <${place}>`);
    if (node.fragment.nodes.some((n) => n.type !== 'Text' || n.data.trim() !== '')) {
      this.islandError(node.start, `the Svelte island <${node.name}> takes JSON props; its tag cannot pass children or snippets`);
    }
    const plain = new Set();
    const bound = [];
    for (const a of node.attributes) {
      if (a.type === 'SpreadAttribute') continue;
      if (a.type !== 'Attribute') {
        this.islandError(a.start, `pass a JSON prop to the Svelte island <${node.name}>; directives belong inside its .island.svelte file`);
        continue;
      }
      if (!a.name.startsWith('request:')) {
        plain.add(a.name);
        continue;
      }
      this.quiet.add(a.start);
      const name = a.name.slice('request:'.length);
      if (a.value === true || Array.isArray(a.value)) {
        this.islandError(a.start, `${a.name} needs one source expression, as in ${a.name}={search("products", options)}`);
        continue;
      }
      bound.push({ name, at: a.start });
      island.request = true;
    }
    for (const { name, at } of bound) {
      if (plain.has(name)) this.islandError(at, `prop ${name} already gets its value from request:${name}`);
    }
  }
}

// exportsName tells whether an export declaration exports a name.
function exportsName(node, name) {
  const d = node.declaration;
  if (d?.type === 'FunctionDeclaration') return d.id?.name === name;
  if (d?.type === 'VariableDeclaration') return d.declarations.some((v) => v.id.type === 'Identifier' && v.id.name === name);
  return node.specifiers.some((s) => (s.exported.name ?? s.exported.value) === name);
}

// walk calls visit for every node of a tree of JavaScript, or of a template
// with the JavaScript in it, with the node it stands in: an attribute stands
// in its element.
function walk(node, visit, parent = null) {
  if (node === null || typeof node !== 'object') return;
  if (Array.isArray(node)) {
    for (const item of node) walk(item, visit, parent);
    return;
  }
  const typed = typeof node.type === 'string';
  if (typed) visit(node, parent);
  for (const key in node) {
    if (key !== 'metadata' && key !== 'loc') walk(node[key], visit, typed ? node : parent);
  }
}

// The requests are answered once all of the above is defined.
const reply = (message) => process.stdout.write(JSON.stringify(message) + '\n');
reply({ ready: true });
for await (const line of createInterface({ input: process.stdin })) {
  const { path, source, module, island, browser, library, lower: program } = JSON.parse(line);
  if (program) reply(lower(source));
  else if (browser) reply(compileBrowser(path, source, module, library));
  else if (island) reply(compileIsland(path, source, module, library));
  else if (library) reply(compileLibrary(path, source));
  else reply(module ? compileModule(path, source) : compileTemplate(path, source));
}
