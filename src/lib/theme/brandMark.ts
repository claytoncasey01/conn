export const BRAND_MARK_SHAPES =
  '<path d="M25.5 7.5H13A5.5 5.5 0 0 0 7.5 13V19A5.5 5.5 0 0 0 13 24.5H25.5" fill="none" stroke="currentColor" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round"/>' +
  '<rect x="22.5" y="13.6" width="6.4" height="4.8" rx="2.4" fill="currentColor"/>'

const C_PATH = 'M25.5 7.5H13A5.5 5.5 0 0 0 7.5 13V19A5.5 5.5 0 0 0 13 24.5H25.5'

export const BRAND_TUBE_SHAPES =
  `<path d="${C_PATH}" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>` +
  '<rect x="22.5" y="13.8" width="6.4" height="4.4" rx="2.2" fill="none" stroke="currentColor" stroke-width="2"/>' +
  `<path class="bm-core" d="${C_PATH}" fill="none" stroke="currentColor" stroke-width=".9" stroke-linecap="round" stroke-linejoin="round"/>`

export const BRAND_PIXEL_SHAPES = '<path d="M10 6h16v4H10zM6 10h4v12H6zM10 22h16v4H10zM24 14h6v4h-6z" fill="currentColor"/>'

export const BRAND_MARK =
  '<svg class="g-brand-mark" viewBox="0 0 32 32" aria-hidden="true" focusable="false">' +
  `<g class="bm-solid">${BRAND_MARK_SHAPES}</g><g class="bm-tube">${BRAND_TUBE_SHAPES}</g><g class="bm-pixel">${BRAND_PIXEL_SHAPES}</g></svg>`
