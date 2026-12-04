# Styles

The document describes how to work with styles: component styles, common files CSS and Tailwind.

## Decisions

- Styles are collected when the project is compiled. At this stage, you can run Tailwind and other utilities.
- Tailwind finds classes by viewing project files as text.
- All styles of the site are collected in one file with a hash in the name, a link to it is before `</head>`; Tailwind connects if it is installed in the project (21 solution November 2026 year).
- `<style>` component is valid only on this component (21 solution November 2026 year).
- Multiple style files and critical styles right in the page postponed (21 November 2026 solution).
- The exception is the `<svelte:options css="injected" />` component: its styles go to `<style>` in `<head>` each page where it is shown, once per page (the decision of the author of the project 22 November 2026 year).

## Implemented, pending approval

### Component Styles

```svelte
<!-- src/components/Card.svelte -->
<a class="card">…</a>

<style>
  .card { border: 1px solid #ddd; }
  a:hover { color: red; }
  :global(body.dark) .card { border-color: #444; }
</style>
```

Component styles compile Svelte:

- The element that selects a component selector receives the `svelte-…` class from the file path hash, and each selector requires this class. `.card` from this file will not affect the `.card` of another component.
- A selector that does not select any component element, Svelte removes from styles and warns about this when assembling.
- `:global(…)` and the `:global { … }` block are valid for the entire site.
- The `@keyframes` names get the component prefix; the `-global-` at the beginning of the name leaves it as is.
- The component does not stylize the elements that came into it with a snippet: they belong to the template that wrote them.

`<style>` inside the element or in `<svelte:head>` remains in the page as written.

### General Style Files

```svelte
<!-- src/pages/+layout.svelte -->
<script>
  import "../styles/main.css"
</script>
```

The style file is connected by import to `<script>`. You can connect it in any `.svelte` file or module; this is usually the root layout.

### One stylesheet per site

All connected files and styles of all components are collected into one `_build/assets/styles.<hash>.css` file. Order of Imports. A link to the file is added to the `<head>` of each page, in place of the `%shugo.head%` of `src/document.html`, after what the templates have given. The file name changes with the content, so the browser caches it forever.

The exception is the `<svelte:options css="injected" />` component: its styles go not to file, but to `<style>` in `<head>` of each page where it is shown, once per page, no matter how many blocks it shows.

An SPA document with styles uses `assets/spa/<id>/spa.<hash>.css` under `_build/` or `_dev/`. The stylesheet contains CSS from the SPA's browser dependencies and any enclosing server layouts. [SPA asset URLs](spas.md#asset-urls) · [SPA layouts and styles](spas.md#layouts-and-styles)

Fonts and images that styles link to via `url(…)` are copied alongside.

### Tailwind

If styles have Tailwind directives (`@import "tailwindcss"`, `@apply`, `@theme`), the file collects Tailwind from the `node_modules` project:

```
npm install tailwindcss @tailwindcss/cli
```

```css
/* src/styles/main.css */
@import "tailwindcss";
```

Classes are in both markup and code lines: `` class={`rounded-lg ${look}`} ``. An example is [examples/tailwind](../examples/tailwind).

## Open questions

- Whether to put the component class only on selected elements and whether to throw out extra selectors like Svelte. Delayed 22 November 2026 year. *Closed 22 November 2026 year by the decision of the author of the project that the templates compiles Svelte: so it is done.*
