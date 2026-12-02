import { describe, expect, it } from 'vitest'
import { lectureUrl } from './lecture-url'

describe('lectureUrl', () => {
  it('points at the lecture inside the course the job was queued for', () => {
    expect(lectureUrl('https://acme.udemy.com/course/aws-practitioner/', 42)).toBe(
      'https://acme.udemy.com/course/aws-practitioner/learn/lecture/42',
    )
  })

  it('drops a lecture path already in the link', () => {
    expect(lectureUrl('https://acme.udemy.com/course/aws-practitioner/learn/lecture/7', 42)).toBe(
      'https://acme.udemy.com/course/aws-practitioner/learn/lecture/42',
    )
  })

  it('gives nothing for a link that is not a course', () => {
    expect(lectureUrl('https://acme.udemy.com/', 42)).toBeUndefined()
    expect(lectureUrl('not a url', 42)).toBeUndefined()
  })
})
