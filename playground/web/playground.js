// The playground: a program of the user, or one of the examples.
// The other data is examples: [{title, code}].
"use strict";

for (const [i, { title }] of data.examples.entries()) $("examples").add(new Option(title, i));
$("examples").add(new Option("Your program", "", false, false), 0);
$("examples").firstChild.hidden = true;
$("examples").onchange = () => {
  if ($("examples").value === "") return;
  replaceAll(data.examples[$("examples").value].code);
  $("scroll").scrollTop = 0;
};

// Keeping the program: in the browser, and in links, which contain it compressed.

function save() {
  const example = data.examples.findIndex(({ code }) => code === source.value);
  $("examples").value = example < 0 ? "" : example;
  try {
    localStorage.setItem("loch", source.value);
  } catch { /* the browser does not allow it: the program is only lost with the page */ }
}

async function convert(bytes, stream) {
  return new Uint8Array(await new Response(new Blob([bytes]).stream().pipeThrough(stream)).arrayBuffer());
}
async function linkTo(text) {
  const packed = await convert(new TextEncoder().encode(text), new CompressionStream("deflate-raw"));
  const code = btoa(String.fromCharCode(...packed)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=/g, "");
  return location.href.split("#")[0] + "#" + code;
}
async function programInLink() {
  if (location.hash.length < 2) return null;
  try {
    const packed = Uint8Array.from(atob(location.hash.slice(1).replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
    return new TextDecoder().decode(await convert(packed, new DecompressionStream("deflate-raw")));
  } catch {
    return null; // not one of our links
  }
}
$("share").hidden = !location.protocol.startsWith("http"); // a link to a local file is useless to others
$("share").onclick = async () => {
  await navigator.clipboard.writeText(await linkTo(source.value));
  $("share").textContent = "Copied";
  setTimeout(() => { $("share").textContent = "Copy link"; }, 1500);
};

async function begin() {
  let saved = null;
  try {
    saved = localStorage.getItem("loch");
  } catch { /* as in save */ }
  source.value = (await programInLink()) ?? saved ?? data.examples[0].code;
  save();
  await start();
}
begin();
