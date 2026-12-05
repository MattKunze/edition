(() => {
  'use strict';

  // 1. Sticky header elevation on scroll.
  const mast = document.querySelector('.mast');
  if (mast) {
    const syncHeader = () => {
      mast.dataset.scrolled = window.scrollY > 12 ? 'true' : 'false';
    };
    syncHeader();
    window.addEventListener('scroll', syncHeader, { passive: true });
  }

  // 2. Native <dialog> lightbox for product screenshots.
  const dialog = document.querySelector('[data-lightbox-dialog]');
  if (dialog && typeof dialog.showModal === 'function') {
    const img = dialog.querySelector('[data-lightbox-img]');
    const caption = dialog.querySelector('[data-lightbox-caption]');
    const rawLink = dialog.querySelector('[data-lightbox-raw]');
    const closeBtn = dialog.querySelector('[data-lightbox-close]');
    let lastTrigger = null;

    const openLightbox = (trigger) => {
      const href = trigger.getAttribute('href');
      if (!href || !img) return;
      const nestedImg = trigger.querySelector('img');
      img.src = href;
      img.alt = nestedImg ? nestedImg.alt : trigger.getAttribute('aria-label') || 'Full-size preview of Edition';
      if (caption) caption.textContent = trigger.getAttribute('data-caption') || '';
      if (rawLink) rawLink.setAttribute('href', href);
      lastTrigger = trigger;
      dialog.showModal();
    };

    document.querySelectorAll('a[data-lightbox]').forEach((link) => {
      link.addEventListener('click', (event) => {
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) {
          return;
        }
        event.preventDefault();
        openLightbox(link);
      });
    });

    if (closeBtn) {
      closeBtn.addEventListener('click', () => dialog.close());
    }
    dialog.addEventListener('click', (event) => {
      if (event.target === dialog) dialog.close();
    });
    dialog.addEventListener('close', () => {
      if (lastTrigger && typeof lastTrigger.focus === 'function') {
        lastTrigger.focus();
      }
    });
  }

  // 3. Copy buttons for terminal and config blocks on /setup/.
  const prose = document.querySelector('.guide-prose');
  if (prose && navigator.clipboard) {
    prose.querySelectorAll('pre').forEach((pre) => {
      const code = pre.querySelector('code');
      const text = (code ? code.textContent : pre.textContent) || '';
      if (!text.trim()) return;

      const wrapper = document.createElement('div');
      wrapper.className = 'code-block';
      pre.parentNode.insertBefore(wrapper, pre);
      wrapper.appendChild(pre);

      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'copy-btn';
      button.textContent = 'Copy';
      button.setAttribute('aria-label', 'Copy code block');

      let resetTimer = 0;
      button.addEventListener('click', async () => {
        try {
          await navigator.clipboard.writeText(text.trimEnd());
          button.textContent = 'Copied';
          button.dataset.copied = 'true';
          window.clearTimeout(resetTimer);
          resetTimer = window.setTimeout(() => {
            button.textContent = 'Copy';
            delete button.dataset.copied;
          }, 1800);
        } catch {
          button.textContent = 'Failed';
        }
      });

      wrapper.appendChild(button);
    });
  }
})();
