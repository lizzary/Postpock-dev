/**
 * Something somebody is used to, rather than a setting of the database: kept in this browser between visits.
 * habit(name, first) → { get, set }; `first` is what it is until it was set.
 */
export const habit = (name, first) => {
  const key = `postpock.ui.${name}`;
  return {
    get: () => { try { const kept = localStorage.getItem(key); return kept == null ? first : JSON.parse(kept); } catch { return first; } },
    set: (value) => { try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* for this visit only */ } },
  };
};
/** Search also for what is close in meaning. */
export const fuzzyHabit = habit('fuzzy', false);
