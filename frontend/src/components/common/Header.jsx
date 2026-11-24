import { h } from 'preact';

export function Header() {
  return (
    <header className="sticky top-0 z-50 w-full bg-[#0b0b0b] border-b border-neutral-800 px-6 h-16 flex items-center justify-between text-neutral-200 font-mono">
      
      {/* Left side: Brand Logo & Workspace Switcher */}
      <div className="flex items-center space-x-6">
        {/* Logo */}
        <div className="flex items-center space-x-2">
          <div className="w-8 h-8 bg-orange-600 rounded flex items-center justify-center font-bold text-black">
            L
          </div>
          <span className="font-semibold tracking-wider text-white">launchpad</span>
        </div>

        <span className="text-neutral-700">/</span>

        {/* Workspace Dropdown */}
        <div className="flex items-center space-x-2 text-sm text-neutral-400 bg-[#121212] border border-neutral-800 px-3 py-1.5 rounded-md cursor-pointer hover:border-neutral-700 transition">
          <span>acme / workspace</span>
          <svg className="w-4 h-4 text-neutral-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7" />
          </svg>
        </div>

      </div>

      {/* Right side: Actions, Search, Notifications, and Profile */}
      <div className="flex items-center space-x-4">
        
        {/* Customize Dashboard Button */}
        <button className="flex items-center space-x-2 bg-[#121212] hover:bg-neutral-800 border border-neutral-800 text-xs px-3 py-1.5 rounded-md transition text-neutral-300">
          <svg className="w-3.5 h-3.5 text-orange-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 6h16M4 12h16m-7 6h7" />
          </svg>
          <span>Customize</span>
          <svg className="w-3 h-3 text-neutral-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7" />
          </svg>
        </button>

        {/* Search Bar Simulation */}
        <div className="hidden md:flex items-center bg-[#121212] border border-neutral-800 rounded-md px-3 py-1.5 text-xs text-neutral-400 space-x-2 w-64">
          <svg className="w-3.5 h-3.5 text-neutral-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
          </svg>
          <span className="flex-1">Search projects...</span>
          <kbd className="bg-neutral-800 text-neutral-400 px-1.5 py-0.5 rounded text-[10px]">⌘K</kbd>
        </div>

        {/* Notifications Icon Button */}
        <button className="p-2 text-neutral-400 hover:text-white hover:bg-neutral-800 rounded-md transition relative">
          <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 17h5l-1.405-1.405A2.032 2.032 0 0118 14.158V11a6.002 6.002 0 00-4-5.659V5a2 2 0 10-4 0v.341C7.67 6.165 6 8.388 6 11v3.159c0 .538-.214 1.055-.595 1.436L4 17h5m6 0v1a3 3 0 11-6 0v-1m6 0H9" />
          </svg>
          {/* Notification dot */}
          <span className="absolute top-1.5 right-1.5 w-2 h-2 bg-orange-500 rounded-full"></span>
        </button>

        {/* Docs Link */}
        <a href="#docs" className="text-xs text-neutral-400 hover:text-white flex items-center space-x-1 transition">
          <span>Docs</span>
          <svg className="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M10 6H6a2 2 0 00-2 2v10a2 2 0 002 2h10a2 2 0 002-2v-4M14 4h6m0 0v6m0-6L10 14" />
          </svg>
        </a>

      </div>
    </header>
  );
}