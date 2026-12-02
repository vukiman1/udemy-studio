import { describe, expect, it } from 'vitest'
import { isSameCourse } from './course-url'

describe('isSameCourse', () => {
  it('matches a lecture link with the course link it belongs to', () => {
    expect(
      isSameCourse(
        'https://Acme.udemy.com/course/go/learn/lecture/42',
        'https://acme.udemy.com/course/go/',
      ),
    ).toBe(true)
  })

  it('keeps courses of other portals or slugs apart', () => {
    expect(
      isSameCourse('https://acme.udemy.com/course/go/', 'https://acme.udemy.com/course/rust/'),
    ).toBe(false)
    expect(
      isSameCourse('https://acme.udemy.com/course/go/', 'https://other.udemy.com/course/go/'),
    ).toBe(false)
  })

  it('never matches text that is not a link', () => {
    expect(isSameCourse('nope', 'nope')).toBe(false)
  })
})
