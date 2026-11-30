import { createContext, useContext } from 'react'

export type ThemeMode = 'dark' | 'light'
export const themeStorageKey = 'traffic-platform-theme'
export function readStoredTheme(): ThemeMode {
  try {
    return window.localStorage.getItem(themeStorageKey) === 'light' ? 'light' : 'dark'
  } catch {
    return 'dark'
  }
}
export const ThemeContext = createContext<{ theme: ThemeMode; setTheme: (theme: ThemeMode) => void }>({ theme: 'dark', setTheme: () => undefined })
export const useTheme = () => useContext(ThemeContext)
