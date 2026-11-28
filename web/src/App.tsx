export default function App() {
  return (
    <div className="flex min-h-screen flex-col bg-slate-50 text-slate-900">
      <header className="border-b border-slate-200 bg-white px-6 py-4">
        <h1 className="text-xl font-semibold tracking-tight">Edition</h1>
      </header>
      <main className="flex flex-1 items-center justify-center p-6">
        <p className="text-sm text-slate-500">
          Your feeds will appear here once the server is connected.
        </p>
      </main>
    </div>
  )
}
