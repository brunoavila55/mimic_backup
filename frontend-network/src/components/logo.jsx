import { cx } from './ui'

/** Mimic's own logo file. */
export function Logo({ size = 32, className }) {
  return <img src="/static/img/logo.svg" alt="" width={size} height={size} className={cx('shrink-0', className)} />
}
