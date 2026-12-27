package com.microsoft.java.debug.plugin.internal;

import java.io.IOException;
import java.net.InetAddress;
import java.net.ServerSocket;

/**
 * Replaces ServerSocket in JavaDebugServer (see debugloopback.go): same constructor, loopback only.
 * adOmnia compiles both classes at the first use, with the compiler and the JDI model of JDT LS.
 */
final class LoopbackServerSocket extends ServerSocket {
    LoopbackServerSocket(int port, int backlog) throws IOException {
        super(port, backlog, InetAddress.getByAddress("localhost", new byte[] {127, 0, 0, 1}));
    }
}
