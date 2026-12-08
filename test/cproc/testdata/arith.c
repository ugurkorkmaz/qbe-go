#include <stdio.h>
int main(void) {
    int x = 1;
    for (int i = 2; i <= 10; i++) x *= i;
    printf("%d %d %d\n", x, x % 7, x / 3);
    return 0;
}
