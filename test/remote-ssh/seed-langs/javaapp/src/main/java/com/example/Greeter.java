package com.example;

public final class Greeter {
    private Greeter() {}

    public static String greet(String who) {
        return "hello " + who;
    }

    public static void main(String[] args) {
        System.out.println(greet("remote"));
    }
}
