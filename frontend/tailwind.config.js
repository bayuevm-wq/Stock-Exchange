/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{js,ts,jsx,tsx}",
  ],
  darkMode: 'class', // Support dark mode switching via a class on <html>
  theme: {
    extend: {
      colors: {
        trading: {
          green: '#00c076',
          red: '#ff3b30',
          darkBg: '#12161a',
          panelBg: '#1e222d',
          border: '#2a2e39',
        }
      }
    },
  },
  plugins: [],
}
