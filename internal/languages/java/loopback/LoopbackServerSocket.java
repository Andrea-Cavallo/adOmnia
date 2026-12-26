package com.microsoft.java.debug.plugin.internal;

import java.io.IOException;
import java.net.InetAddress;
import java.net.ServerSocket;

/**
 * Replaces ServerSocket in JavaDebugServer (see debugloopback.go): same constructor, loopback only.
 * Rebuild both classes, with jdimodel.jar taken from org.eclipse.jdt.debug_*.jar of JDT LS:
 * javac --release 11 -g:none -cp jdimodel.jar -d (dir) internal/languages/java/loopback/*.java
 */
final class LoopbackServerSocket extends ServerSocket {
    LoopbackServerSocket(int port, int backlog) throws IOException {
        super(port, backlog, InetAddress.getByAddress("localhost", new byte[] {127, 0, 0, 1}));
    }
}
