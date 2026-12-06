// The page as one HTML file, as it is now: the DOM with what forms hold,
// open shadow roots as declarative shadow DOM, stylesheets the page could
// read inlined, addresses made absolute by a <base>, and scripts left out
// unless asked for; password fields are emptied. The options are replaced with {selector, scripts} by rex-web.
(() => {
  const options = /*OPTIONS*/null;
  const source = options.selector ? document.querySelector(options.selector) : document.documentElement;
  if (!source) throw new Error(`nothing on the page matches ${options.selector}`);
  const copy = source.cloneNode(true);

  // Walk the page and its copy together: what isn't in the markup (field
  // values, shadow roots, canvases) goes into the copy's markup.
  const a = document.createTreeWalker(source, NodeFilter.SHOW_ELEMENT);
  const b = document.createTreeWalker(copy, NodeFilter.SHOW_ELEMENT);
  const shadows = [];
  for (let el = a.currentNode, twin = b.currentNode; el && twin; el = a.nextNode(), twin = b.nextNode()) {
    switch (el.localName) {
      case 'input':
        if (el.type === 'checkbox' || el.type === 'radio') {
          el.checked ? twin.setAttribute('checked', '') : twin.removeAttribute('checked');
        } else if (el.type === 'password') {
          twin.removeAttribute('value'); // never passed on, even from the markup
        } else if (el.type !== 'file') {
          twin.setAttribute('value', el.value);
        }
        break;
      case 'textarea': twin.textContent = el.value; break;
      case 'option': el.selected ? twin.setAttribute('selected', '') : twin.removeAttribute('selected'); break;
      case 'canvas':
        try { twin.setAttribute('data-rex-web-image', el.toDataURL()); } catch (e) {}
        break;
      case 'details': el.open ? twin.setAttribute('open', '') : twin.removeAttribute('open'); break;
    }
    if (el.shadowRoot) shadows.push([twin, el.shadowRoot]);
  }
  for (const [twin, root] of shadows) {
    const t = document.createElement('template');
    t.setAttribute('shadowrootmode', root.mode);
    t.innerHTML = root.innerHTML;
    for (const sheet of root.adoptedStyleSheets || []) {
      const style = document.createElement('style');
      style.textContent = [...sheet.cssRules].map(r => r.cssText).join('\n');
      t.content.prepend(style);
    }
    twin.prepend(t);
  }

  // Stylesheets: rules the page can read replace their <link>; others stay
  // linked, by absolute address.
  let inlined = 0, linked = 0;
  const sheets = new Map([...document.styleSheets].filter(s => s.ownerNode).map(s => [s.ownerNode, s]));
  const links = [...source.querySelectorAll('link[rel~="stylesheet"]')];
  const twins = [...copy.querySelectorAll('link[rel~="stylesheet"]')];
  links.forEach((link, i) => {
    const twin = twins[i];
    const sheet = sheets.get(link);
    if (!twin) return;
    let rules = null;
    try { rules = sheet && [...sheet.cssRules].map(r => r.cssText).join('\n'); } catch (e) {}
    if (rules != null) {
      const style = document.createElement('style');
      style.setAttribute('data-href', link.href);
      if (link.media) style.setAttribute('media', link.media);
      style.textContent = rules;
      twin.replaceWith(style);
      inlined++;
    } else {
      twin.setAttribute('href', link.href);
      linked++;
    }
  });
  const adopted = (document.adoptedStyleSheets || []).map(s => [...s.cssRules].map(r => r.cssText).join('\n')).join('\n');

  let removed = 0;
  if (!options.scripts) {
    for (const s of copy.querySelectorAll('script')) {
      if (s.type && !/javascript|module|^$/i.test(s.type)) continue; // data: JSON, templates
      s.remove();
      removed++;
    }
    for (const el of copy.querySelectorAll('*')) {
      for (const attr of [...el.attributes]) if (/^on/i.test(attr.name)) el.removeAttribute(attr.name);
    }
  }

  const note = `Snapshot of ${location.href} taken ${new Date().toISOString()} by rex-web: ` +
    `${inlined} stylesheet(s) inlined, ${linked} left linked (the page may not read them), ` +
    (options.scripts ? 'scripts kept.' : `${removed} script(s) and inline event handlers left out.`);
  if (options.selector) return `<!-- ${note} Only ${options.selector}. -->\n` + copy.outerHTML + '\n';
  let head = copy.querySelector('head');
  if (!head) { head = document.createElement('head'); copy.prepend(head); }
  if (!copy.querySelector('base[href]')) {
    const base = document.createElement('base');
    base.href = document.baseURI;
    head.prepend(base);
  }
  if (adopted) {
    const style = document.createElement('style');
    style.setAttribute('data-from', 'adoptedStyleSheets');
    style.textContent = adopted;
    head.append(style);
  }
  const doctype = document.doctype ? `<!DOCTYPE ${document.doctype.name}>` : '<!DOCTYPE html>';
  return `${doctype}\n<!-- ${note} -->\n${copy.outerHTML}\n`;
})()
