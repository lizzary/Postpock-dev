import { useRef } from 'react';

/**
 * A value as it was when `still` began. A page whose subject is being deleted goes on showing it until the next page is
 * there, instead of saying for a moment that there is no such thing.
 */
export function useKept(value, still) {
  const kept = useRef(value);
  if (!still) kept.current = value;
  return kept.current;
}
