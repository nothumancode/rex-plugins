// The page as Markdown, for an agent to read: what is rendered, in reading
// order. Hidden elements are left out, open shadow DOM is read where it is
// shown, links and images get absolute addresses, and form fields say what
// they hold. The options are replaced with {selector, main} by rex-web.
(() => {
  const options = /*OPTIONS*/null;
  const SKIP = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'HEAD', 'META', 'LINK', 'svg', 'SVG', 'CANVAS', 'MAP', 'AREA', 'SOURCE', 'TRACK', 'PARAM']);
  // Elements that are inline unless the page says otherwise.
  const INLINE = new Set(['A', 'ABBR', 'B', 'BDI', 'BDO', 'BUTTON', 'CITE', 'CODE', 'DEL', 'DFN', 'EM', 'I', 'IMG', 'INPUT', 'INS', 'KBD', 'LABEL',
    'MARK', 'Q', 'S', 'SAMP', 'SELECT', 'SMALL', 'SPAN', 'STRONG', 'SUB', 'SUP', 'TEXTAREA', 'TIME', 'U', 'VAR']);
  const BLOCK = new Set(['ADDRESS', 'ARTICLE', 'ASIDE', 'BODY', 'DIV', 'DL', 'DD', 'DT', 'FIELDSET', 'FIGCAPTION', 'FIGURE', 'FOOTER', 'FORM', 'HEADER', 'HGROUP', 'MAIN', 'NAV', 'SECTION', 'P', 'LEGEND', 'DETAILS', 'SUMMARY', 'CENTER', 'DIALOG', 'SEARCH', 'MENU']);

  const visible = el => {
    if (el.checkVisibility) return el.checkVisibility({ checkVisibilityCSS: true, contentVisibilityAuto: false });
    const s = getComputedStyle(el);
    return s.display !== 'none' && s.visibility !== 'hidden';
  };
  const abs = u => { try { return new URL(u, document.baseURI).href; } catch (e) { return u; } };
  const squash = t => t.replace(/[ \t\n\r\f\u00a0]+/g, ' ');
  const escapeText = t => t.replace(/([\\`*_[\]<>])/g, '\\$1').replace(/^(\s*)([#>+-]|\d+\.)(\s)/, '$1\\$2$3');
  const cell = t => t.replace(/\|/g, '\\|').replace(/\s*\n\s*/g, '<br>').trim();

  // The children an element shows: its shadow tree's, slots filled in.
  const kids = node => {
    if (node.shadowRoot) return [...node.shadowRoot.childNodes];
    if (node.localName === 'slot') {
      const assigned = node.assignedNodes({ flatten: true });
      return assigned.length ? assigned : [...node.childNodes];
    }
    if (node.localName === 'iframe' || node.localName === 'frame') {
      try {
        const doc = node.contentDocument;
        if (doc && doc.body) return [doc.body];
      } catch (e) {}
      return [];
    }
    return [...node.childNodes];
  };

  // Inline text of a node: Markdown spans, no block structure.
  const inline = (node, pre) => {
    let out = '';
    for (const child of kids(node)) out += span(child, pre);
    return out;
  };
  const span = (node, pre) => {
    if (node.nodeType === Node.TEXT_NODE) return pre ? node.data : escapeText(squash(node.data));
    if (node.nodeType !== Node.ELEMENT_NODE) return '';
    const el = node;
    const tag = el.tagName.toUpperCase();
    if (SKIP.has(tag) || !visible(el)) return '';
    switch (tag) {
      case 'BR': return pre ? '\n' : '  \n';
      case 'STRONG': case 'B': return wrap('**', inline(el, pre));
      case 'EM': case 'I': case 'CITE': case 'DFN': return wrap('*', inline(el, pre));
      case 'DEL': case 'S': case 'STRIKE': return wrap('~~', inline(el, pre));
      case 'CODE': case 'KBD': case 'SAMP': case 'TT': {
        if (pre) return el.textContent;
        const t = el.textContent.replace(/\s+/g, ' ');
        if (!t.trim()) return '';
        const fence = t.includes('`') ? '``' : '`';
        return fence + (fence.length > 1 ? ' ' : '') + t + (fence.length > 1 ? ' ' : '') + fence;
      }
      case 'A': {
        const text = inline(el, pre).trim();
        const href = el.getAttribute('href');
        if (!href || href.startsWith('javascript:')) return text;
        if (!text) return '';
        return `[${text}](${abs(href)})`;
      }
      case 'IMG': {
        const alt = (el.getAttribute('alt') || '').trim();
        const src = el.currentSrc || el.src;
        if (!src || src.startsWith('data:')) return alt ? `[image: ${alt}]` : '';
        return `![${alt.replace(/[[\]]/g, '')}](${abs(src)})`;
      }
      case 'INPUT': return field(el);
      case 'TEXTAREA': return `[text area${label(el)}: "${el.value}"]`;
      case 'SELECT': {
        const chosen = [...el.selectedOptions].map(o => o.label).join(', ');
        const all = [...el.options].map(o => o.label.trim()).filter(Boolean);
        const more = all.length > 12 ? `, … ${all.length} in all` : '';
        return `[choice${label(el)}: "${chosen}" of ${all.slice(0, 12).join(' | ')}${more}]`;
      }
      case 'BUTTON': {
        const t = squash(el.innerText || el.getAttribute('aria-label') || '').trim();
        return t ? `[button: ${t}]` : '';
      }
      case 'SUP': return '^' + inline(el, pre);
      case 'SUB': return '~' + inline(el, pre);
      case 'MARK': return wrap('==', inline(el, pre));
      default: {
        // A block inside inline content (a div in a link, say) still breaks the line.
        const t = inline(el, pre);
        const display = getComputedStyle(el).display;
        if (!pre && (display === 'block' || display === 'flex' || display === 'grid' || display === 'list-item' || display === 'table')) return ' ' + t.trim() + ' ';
        return t;
      }
    }
  };
  const wrap = (mark, t) => {
    const inner = t.trim();
    if (!inner) return t;
    const lead = t.match(/^\s*/)[0], tail = t.match(/\s*$/)[0];
    return `${lead}${mark}${inner}${mark}${tail}`;
  };
  // A field's name, unless a <label> on the page already says it.
  const label = el => {
    if (el.labels && el.labels.length && visible(el.labels[0]) && el.labels[0].innerText.trim()) return '';
    const name = el.getAttribute('aria-label') || el.getAttribute('placeholder') || el.getAttribute('name') || '';
    return name ? ` "${name}"` : '';
  };
  const field = el => {
    const type = (el.type || 'text').toLowerCase();
    switch (type) {
      case 'hidden': return '';
      case 'checkbox': return `[${el.checked ? 'x' : ' '}]${label(el)}`;
      case 'radio': return `(${el.checked ? '•' : ' '})${label(el)}`;
      case 'submit': case 'button': case 'reset': return `[button: ${el.value || type}]`;
      case 'image': return `[button: ${el.alt || 'image'}]`;
      case 'password': return `[password field${label(el)}${el.value ? ': (filled)' : ''}]`;
      case 'file': return `[file field${label(el)}]`;
      default: return `[${type} field${label(el)}: "${el.value}"]`;
    }
  };

  // Blocks: each returns Markdown lines; blank lines separate blocks.
  const blocks = (node, depth) => {
    const out = [];
    let line = '';
    const flush = () => {
      const t = line.replace(/[ \t]+\n/g, '\n').replace(/\n[ \t]+/g, '\n').replace(/[ \t]{2,}/g, ' ').trim();
      if (t) out.push(t);
      line = '';
    };
    // A flex or grid container makes its children blocks, to lay them out:
    // an input, link or span there is still read as inline, with its value
    // or address, and a row's children on one line ("( ) Friday", a nav's
    // links).
    let laidOut = false, row = false;
    if (node.nodeType === Node.ELEMENT_NODE) {
      const s = getComputedStyle(node);
      laidOut = /flex|grid/.test(s.display);
      row = /flex/.test(s.display) && !s.flexDirection.startsWith('column');
    }
    for (const child of kids(node)) {
      if (child.nodeType === Node.TEXT_NODE) { line += span(child, false); continue; }
      if (child.nodeType !== Node.ELEMENT_NODE) continue;
      const el = child;
      const tag = el.tagName.toUpperCase();
      if (SKIP.has(tag) || !visible(el)) continue;
      if (laidOut && INLINE.has(tag)) {
        const t = span(el, false);
        if (row) line += ' ' + t + ' ';
        else { flush(); line = t; flush(); }
        continue;
      }
      const display = getComputedStyle(el).display;
      const blockish = BLOCK.has(tag) || /^H[1-6]$/.test(tag) || ['UL', 'OL', 'PRE', 'BLOCKQUOTE', 'TABLE', 'HR', 'LI', 'IFRAME'].includes(tag) ||
        el.shadowRoot || display === 'block' || display === 'flex' || display === 'grid' || display === 'table' || display === 'list-item';
      if (!blockish) { line += span(el, false); continue; }
      flush();
      out.push(...block(el, depth));
    }
    flush();
    return out;
  };
  const block = (el, depth) => {
    const tag = el.tagName.toUpperCase();
    if (/^H[1-6]$/.test(tag)) {
      const t = squash(inline(el, false)).trim();
      return t ? ['#'.repeat(+tag[1]) + ' ' + t] : [];
    }
    switch (tag) {
      case 'HR': return ['---'];
      case 'PRE': {
        const code = el.querySelector('code');
        const lang = ((code && code.className) || el.className || '').match(/(?:lang|language)-([\w+#.-]+)/);
        const text = el.innerText.replace(/\n+$/, '');
        const fence = text.includes('```') ? '~~~~' : '```';
        return [fence + (lang ? lang[1] : '') + '\n' + text + '\n' + fence];
      }
      case 'BLOCKQUOTE': return [blocks(el, depth).join('\n\n').split('\n').map(l => '> ' + l).join('\n')];
      case 'UL': case 'OL': case 'MENU': return [list(el, depth)];
      case 'TABLE': return [table(el)];
      case 'IFRAME': {
        const inner = blocks(el, depth);
        return inner.length ? inner : [`[frame: ${abs(el.src || '')}]`];
      }
      case 'DETAILS': {
        const summary = el.querySelector(':scope > summary');
        const head = summary ? squash(inline(summary, false)).trim() : 'Details';
        if (!el.open) return [`▸ ${head}`];
        return [`▾ ${head}`, ...blocks(el, depth).filter((b, i) => !(i === 0 && summary && b === head))];
      }
      case 'LI': return [list({ children: [el], tagName: 'UL' }, depth)];
      default: return blocks(el, depth);
    }
  };
  const list = (el, depth) => {
    const ordered = el.tagName.toUpperCase() === 'OL';
    let n = ordered ? (parseInt(el.getAttribute && el.getAttribute('start'), 10) || 1) : 0;
    const lines = [];
    for (const li of el.children) {
      if (li.tagName.toUpperCase() !== 'LI' || !visible(li)) continue;
      const marker = ordered ? `${n++}. ` : '- ';
      const parts = blocks(li, depth + 1);
      // A nested list follows its item's text without a blank line.
      const body = parts.reduce((all, p, i) => i === 0 ? p : all + (/^(- |\d+\. )/.test(p) ? '\n' : '\n\n') + p, '').split('\n');
      const pad = ' '.repeat(marker.length);
      lines.push(marker + (body[0] || ''), ...body.slice(1).map(l => (l ? pad + l : l)));
    }
    return lines.join('\n');
  };
  const table = el => {
    const rows = [...el.rows].filter(r => visible(r)).map(r => [...r.cells].map(c => cell(squash(inline(c, false)))));
    if (!rows.length) return '';
    const width = Math.max(...rows.map(r => r.length));
    const pad = r => r.concat(Array(width - r.length).fill(''));
    const [head, ...body] = rows.map(pad);
    return ['| ' + head.join(' | ') + ' |', '|' + ' --- |'.repeat(width), ...body.map(r => '| ' + r.join(' | ') + ' |')].join('\n');
  };

  let root = document.body;
  if (options.selector) {
    root = document.querySelector(options.selector);
    if (!root) throw new Error(`nothing on the page matches ${options.selector}`);
  } else if (options.main) {
    root = document.querySelector('main, [role=main], article') || document.body;
  }
  if (!root) return '';
  const body = (root === document.body || root.matches('main, [role=main], article') ? blocks(root, 0) : block(root, 0)).join('\n\n');
  const head = [];
  if (!options.selector && document.title) head.push('# ' + squash(document.title).trim());
  if (!options.selector) head.push(`<${location.href}>`);
  return (head.length ? head.join('\n\n') + '\n\n' : '') + body.replace(/\n{3,}/g, '\n\n').trim() + '\n';
})()
