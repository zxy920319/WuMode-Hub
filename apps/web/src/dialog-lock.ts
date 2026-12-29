// Native and React dialogs can be closed or unmounted in any order.
const selector = "dialog[open]";
function updateLock() {
  const opened = document.querySelectorAll(selector);
  document.documentElement.classList.toggle("dialog-open", opened.length > 0);
  for (const dialog of opened) dialog.toggleAttribute("data-nested", !!dialog.querySelector(selector));
}
function includesDialog(node: Node) {
  return node instanceof Element && (node.matches(selector) || !!node.querySelector(selector));
}
new MutationObserver(records => {
  for (const record of records) {
    if (record.target instanceof HTMLDialogElement ||
        Array.from(record.removedNodes).some(includesDialog) ||
        Array.from(record.addedNodes).some(includesDialog)) {
      updateLock();
      break;
    }
  }
}).observe(document.documentElement, {
  subtree: true, childList: true, attributes: true, attributeFilter: ["open"],
});
updateLock();
