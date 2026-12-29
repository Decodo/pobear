(() => {
  const root = document.documentElement;
  const hasShadow = (node) => [...node.querySelectorAll("*")].some((el) => el.shadowRoot);
  if (!hasShadow(document)) {
    return root.outerHTML;
  }

  const inactive = document.implementation.createHTMLDocument("");

  const shown = (node) => {
    if (node.localName !== "slot" || !(node.getRootNode() instanceof ShadowRoot)) {
      return [copy(node)];
    }
    const assigned = node.assignedNodes();
    return (assigned.length > 0 ? assigned : [...node.childNodes]).flatMap(shown);
  };

  const copy = (node) => {
    if (node.localName === "template") {
      return inactive.importNode(node, true);
    }
    const out = inactive.importNode(node, false);
    for (const child of (node.shadowRoot ?? node).childNodes) {
      out.append(...shown(child));
    }
    return out;
  };

  return copy(root).outerHTML;
})()
