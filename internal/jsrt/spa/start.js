// What the document of an SPA runs.
import { mount } from "svelte";

import "shugo:spa-page"; // so that it goes into the file of what it gives
import { begin } from "shugo:spa-state";
import View from "shugo:spa-view";

begin(() => mount(View, { target: document.querySelector("[data-shugo-spa]") }));
