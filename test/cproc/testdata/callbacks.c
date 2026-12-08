#include <stdio.h>
static int add(int a, int b) { return a + b; }
static int mul(int a, int b) { return a * b; }
static int apply(int (*f)(int, int), int a, int b) { return f(a, b); }
int main(void) {
    printf("%d %d\n", apply(add, 4, 5), apply(mul, 4, 5));
    return 0;
}
