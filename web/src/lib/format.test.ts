import { describe, expect, it } from 'vitest'
import {
  articleExcerpt,
  cleanExcerptText,
  extractPreviewImageUrl,
} from './format'

describe('cleanExcerptText', () => {
  it('normalizes runs of whitespace and trims the result', () => {
    expect(cleanExcerptText('  First\n\n paragraph\tsecond  ')).toBe(
      'First paragraph second',
    )
  })

  it('strips bracketed read-more tokens anywhere in the text', () => {
    expect(cleanExcerptText('News [Read More] today')).toBe('News today')
    expect(cleanExcerptText('First sentence [ Read More ]')).toBe(
      'First sentence',
    )
    expect(cleanExcerptText('One […] two')).toBe('One two')
    expect(cleanExcerptText('One [Continue Reading] two')).toBe('One two')
  })

  it('keeps ordinary bracketed notes that are not truncation markers', () => {
    expect(cleanExcerptText('[Update] The launch moved.')).toBe(
      '[Update] The launch moved.',
    )
  })

  it('strips WordPress syndication trailers', () => {
    expect(
      cleanExcerptText(
        'Story body. The post Story Title appeared first on Example Site.',
      ),
    ).toBe('Story body.')
    expect(
      cleanExcerptText(
        'Story body. The post Story Title first appeared on Example Site',
      ),
    ).toBe('Story body.')
  })

  it('keeps ordinary prose that starts with "The post"', () => {
    expect(
      cleanExcerptText(
        'The post office appeared first on the left of the street, and then the story continued.',
      ),
    ).toBe(
      'The post office appeared first on the left of the street, and then the story continued.',
    )
    expect(
      cleanExcerptText(
        'We discussed the post office. It appeared first on the scene in 1900.',
      ),
    ).toBe(
      'We discussed the post office. It appeared first on the scene in 1900.',
    )
  })

  it('strips Related posts trailers', () => {
    expect(
      cleanExcerptText('Body text. Related posts: Other one, Other two'),
    ).toBe('Body text.')
    expect(cleanExcerptText('Body text. Related post: Another')).toBe(
      'Body text.',
    )
  })

  it.each([
    'Read more...',
    'Read more →',
    'Continue reading...',
    'Continue reading →',
    'Read the full article...',
  ])('strips the trailing token %s', (trailer) => {
    expect(cleanExcerptText(`Body text. ${trailer}`)).toBe('Body text.')
  })

  it('leaves ordinary prose untouched', () => {
    expect(cleanExcerptText('Read more about this in our next issue.')).toBe(
      'Read more about this in our next issue.',
    )
    expect(cleanExcerptText('The band first appeared on stage.')).toBe(
      'The band first appeared on stage.',
    )
    expect(cleanExcerptText('She first appeared on television in 1998.')).toBe(
      'She first appeared on television in 1998.',
    )
    expect(
      cleanExcerptText(
        'The post was about cats and it appeared first on my list.',
      ),
    ).toBe('The post was about cats and it appeared first on my list.')
    expect(cleanExcerptText('We wanted to read more')).toBe(
      'We wanted to read more',
    )
  })
})

describe('articleExcerpt', () => {
  it('prefers the snippet and cleans truncation tokens', () => {
    expect(
      articleExcerpt({
        snippet: 'Lead text [Read More]',
        content_text: 'Fallback body',
      }),
    ).toBe('Lead text')
  })

  it('falls back to content_text and strips syndication trailers', () => {
    expect(
      articleExcerpt({
        content_text:
          'Plain body. The post Title appeared first on Example Site.',
      }),
    ).toBe('Plain body.')
  })

  it('strips tags and WordPress trailers from content_html', () => {
    expect(
      articleExcerpt({
        content_html:
          '<p>HTML body.</p><p>The post <a href="https://example.com">Title</a> appeared first on <a href="https://example.com">Site</a>.</p>',
      }),
    ).toBe('HTML body.')
  })
})

describe('extractPreviewImageUrl', () => {
  it('returns the first safe absolute image URL', () => {
    expect(
      extractPreviewImageUrl('<p><img src="https://example.com/lead.jpg" width="640"></p>'),
    ).toBe('https://example.com/lead.jpg')
  })

  it('accepts single-quoted and unquoted src attributes', () => {
    expect(
      extractPreviewImageUrl("<img alt='x' src='https://example.com/b.jpg'>"),
    ).toBe('https://example.com/b.jpg')
    expect(extractPreviewImageUrl('<img src=https://example.com/c.jpg>')).toBe(
      'https://example.com/c.jpg',
    )
  })

  it('decodes HTML entities in the URL', () => {
    expect(
      extractPreviewImageUrl('<img src="https://example.com/i.jpg?a=1&amp;b=2">'),
    ).toBe('https://example.com/i.jpg?a=1&b=2')
  })

  it('skips 1x1 tracking pixels and returns the real image', () => {
    expect(
      extractPreviewImageUrl(
        '<img src="https://example.com/tracking.gif" width="1" height="1"><img src="https://example.com/real.jpg" width="600">',
      ),
    ).toBe('https://example.com/real.jpg')
    expect(
      extractPreviewImageUrl(
        '<img src="https://example.com/tracking.gif" width="1px"><img src="https://example.com/real.jpg">',
      ),
    ).toBe('https://example.com/real.jpg')
  })

  it('skips obvious tracker, gravatar, addtoany, and pixel URLs', () => {
    expect(
      extractPreviewImageUrl(
        '<img src="https://www.gravatar.com/avatar/x.png"><img src="https://example.com/addtoany.png"><img src="https://example.com/pixel.png"><img src="https://example.com/fine.jpg">',
      ),
    ).toBe('https://example.com/fine.jpg')
  })

  it('skips unsafe and relative URLs before returning a safe image', () => {
    expect(
      extractPreviewImageUrl(
        '<img src="javascript:alert(1)"><img src="/relative.jpg"><img src="https://example.com/ok.jpg">',
      ),
    ).toBe('https://example.com/ok.jpg')
  })

  it('returns undefined when there is no image', () => {
    expect(extractPreviewImageUrl(undefined)).toBeUndefined()
    expect(extractPreviewImageUrl('<p>no image here</p>')).toBeUndefined()
    expect(
      extractPreviewImageUrl('<img src="https://example.com/pixel.gif" width="1" height="1">'),
    ).toBeUndefined()
  })
})
