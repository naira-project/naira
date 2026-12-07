declare const Luigi: { ux(): { collapseLeftSideNav(collapsed: boolean): void } };

const COLLAPSED_CLASS = 'semiCollapsed';
const CONTAINER_SELECTOR = '.fd-tool-layout__navigation-container';

function createFooter(): HTMLElement {
  const footer = document.createElement('div');
  footer.className = 'naira-fold-footer';

  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'naira-fold-toggle';
  button.title = 'Toggle navigation';
  button.setAttribute('aria-label', 'Toggle navigation');
  button.addEventListener('click', () => {
    Luigi.ux().collapseLeftSideNav(!document.body.classList.contains(COLLAPSED_CLASS));
  });

  footer.appendChild(button);
  return footer;
}

/** Keeps a fold-toggle footer as the last child of Luigi's nav container, re-adding it if Luigi re-renders. */
export function mountFoldToggle(): void {
  const footer = createFooter();
  const ensureMounted = () => {
    const container = document.querySelector(CONTAINER_SELECTOR);
    if (container && container.lastElementChild !== footer) {
      container.appendChild(footer);
    }
  };

  // Luigi may replace the container itself, so the observer has to watch from
  // the body. ensureMounted is a cheap query and compare.
  new MutationObserver(ensureMounted).observe(document.body, { childList: true, subtree: true });
  ensureMounted();
}
