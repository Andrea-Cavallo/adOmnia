package com.microsoft.java.debug.plugin.internal;

import com.sun.jdi.connect.Connector;
import java.io.IOException;
import java.lang.reflect.Field;
import java.net.ServerSocket;
import java.util.Map;
import org.eclipse.jdi.internal.VirtualMachineManagerImpl;
import org.eclipse.jdi.internal.connect.SocketListeningConnectorImpl;

/**
 * Replaces SocketListeningConnectorImpl in AdvancedLaunchingConnector (see debugloopback.go). The original waits
 * for the launched JVM on every address and ignores the host; here the waiting socket is on the loopback.
 * The simple name makes the full name as long as the original one, which the patch relies on.
 */
final class LoopbackJdiConnector extends SocketListeningConnectorImpl {
    LoopbackJdiConnector(VirtualMachineManagerImpl manager) {
        super(manager);
    }

    @Override
    public String startListening(Map<String, ? extends Connector.Argument> arguments) throws IOException {
        ServerSocket socket = new LoopbackServerSocket(0, 1);
        try {
            Field service = transport().getClass().getDeclaredField("service");
            service.setAccessible(true);
            Object transportService = service.get(transport());
            Field listener = transportService.getClass().getDeclaredField("fServerSocket");
            listener.setAccessible(true);
            listener.set(transportService, socket);
        } catch (ReflectiveOperationException | RuntimeException unexpected) {
            socket.close();
            throw new IOException("this version of the Java debugger cannot wait on the loopback", unexpected);
        }
        return "127.0.0.1:" + socket.getLocalPort();
    }
}
