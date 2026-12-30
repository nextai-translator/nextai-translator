import { events } from './bindings'

export function onSettingsSave() {
    void events.configUpdatedEvent.emit()
}
