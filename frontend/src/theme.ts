import { createContext, useContext } from 'react'

export type ThemeMode = 'dark' | 'light'
export const themeStorageKey = 'traffic-platform-theme'
export function readStoredTheme(): ThemeMode {
  try {
    return window.localStorage.getItem(themeStorageKey) === 'dark' ? 'dark' : 'light'
  } catch {
    return 'light'
  }
}
export const ThemeContext = createContext<{ theme: ThemeMode; setTheme: (theme: ThemeMode) => void }>({ theme: 'light', setTheme: () => undefined })
export const useTheme = () => useContext(ThemeContext)
