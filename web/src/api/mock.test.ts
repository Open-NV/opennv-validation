import { describe, expect, it } from 'vitest';
import { MockOpenNvApi, demoDefinitions, demoDevices } from './mock';
import { defaultSelector } from '../components/conditionModel';

describe('MockOpenNvApi', () => {
  it('exposes all eight target platforms', async () => {
    const devices = await new MockOpenNvApi().getDevices();
    expect(new Set(devices.map((device) => device.platform))).toHaveLength(8);
  });

  it('creates a queued run with exact task cardinality', async () => {
    const api = new MockOpenNvApi();
    const run = await api.createRun({ name: 'Test run', mode: 'emulated', selector: defaultSelector, targetEstimate: 20, commands: ['show version', 'show interfaces'] });
    expect(run.state).toBe('queued');
    expect(run.tasks).toBe(40);
    expect(run.synthetic).toBe(true);
    expect((await api.getRun(run.id)).name).toBe('[Demo] Test run');
  });

  it('never simulates a real-network execution', async () => {
    const api = new MockOpenNvApi();
    await expect(api.createRun({ name: 'Unsafe demo run', mode: 'real', selector: defaultSelector, targetEstimate: 1, commands: ['show version'] }))
      .rejects.toThrow('no real devices were contacted');
  });

  it('renders deterministic output and fails closed on a required missing field', async () => {
    const api = new MockOpenNvApi();
    const iosDefinition = demoDefinitions.find((definition) => definition.platform === 'cisco_iosxe')!;
    const iosDevice = demoDevices.find((device) => device.platform === 'cisco_iosxe')!;
    const first = await api.renderOutput(iosDefinition.id, iosDevice.id);
    const second = await api.renderOutput(iosDefinition.id, iosDevice.id);
    expect(first.output).toBe(second.output);
    expect(first.output).toContain(iosDevice.version);

    const f5Definition = demoDefinitions.find((definition) => definition.platform === 'f5_tmos')!;
    const f5Missing = demoDevices.find((device) => device.platform === 'f5_tmos' && !device.image)!;
    await expect(api.renderOutput(f5Definition.id, f5Missing.id)).rejects.toThrow('required binding');
  });
});
