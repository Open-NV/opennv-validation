import { Navigate, Route, Routes } from 'react-router-dom';
import { Layout } from './components/Layout';
import { CommandRunner } from './pages/CommandRunner';
import { Dashboard } from './pages/Dashboard';
import { Emulator } from './pages/Emulator';
import { Inventory } from './pages/Inventory';
import { Repositories } from './pages/Repositories';
import { Runs } from './pages/Runs';
import { SettingsPage } from './pages/Settings';
import { Validations } from './pages/Validations';

export default function App() {
  return <Routes><Route element={<Layout />}>
    <Route index element={<Dashboard />} />
    <Route path="inventory" element={<Inventory />} />
    <Route path="commands" element={<CommandRunner />} />
    <Route path="validations" element={<Validations />} />
    <Route path="runs/:runId?" element={<Runs />} />
    <Route path="emulator" element={<Emulator />} />
    <Route path="repositories" element={<Repositories />} />
    <Route path="settings" element={<SettingsPage />} />
    <Route path="*" element={<Navigate to="/" replace />} />
  </Route></Routes>;
}
